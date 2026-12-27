package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Vault stores API keys and broker secrets encrypted at rest with AES-256-GCM.
// Plaintext secrets are NEVER returned to HTTP clients; only masked previews are exposed.
type Vault struct {
	mu       sync.RWMutex
	dataDir  string
	filePath string
	key      [32]byte
	secrets  map[string]string
}

func New(dataDir string) (*Vault, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	salt, err := loadOrCreateSalt(dataDir)
	if err != nil {
		return nil, err
	}
	primaryKey := deriveStableKey(dataDir, salt)
	legacyKey := deriveLegacyHostnameKey(dataDir, salt)

	v := &Vault{
		dataDir:  dataDir,
		filePath: filepath.Join(dataDir, "vault.enc"),
		key:      primaryKey,
		secrets:  make(map[string]string),
	}

	if lerr := v.loadWithKeys(v.filePath, primaryKey, legacyKey); lerr != nil && !errors.Is(lerr, os.ErrNotExist) {
		// Attempt transparent recovery from rolling .bak or .pre-update snapshot before quarantining corrupt file
		restored := false
		for _, cand := range []string{v.filePath + ".bak", v.filePath + ".pre-update"} {
			if rerr := v.loadWithKeys(cand, primaryKey, legacyKey); rerr == nil {
				restored = true
				_ = v.saveLocked()
				break
			}
		}
		if !restored {
			bak := v.filePath + ".corrupt"
			_ = os.Rename(v.filePath, bak)
			v.secrets = make(map[string]string)
		}
	}
	return v, nil
}

// loadOrCreateSalt reads .vault.salt (falling back to .vault.salt.pre-update) and ONLY creates a fresh salt
// when the file genuinely does not exist (never overwrites on transient AV/antivirus file lock errors!).
func loadOrCreateSalt(dataDir string) ([]byte, error) {
	saltPath := filepath.Join(dataDir, ".vault.salt")
	for i := 0; i < 4; i++ {
		salt, err := os.ReadFile(saltPath)
		if err == nil && len(salt) >= 32 {
			return salt, nil
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			// Transient sharing/antivirus lock — back off and retry instead of regenerating salt!
			time.Sleep(time.Duration(40*(i+1)) * time.Millisecond)
			continue
		}
		// Missing primary salt: try recovering from pre-update backup first
		if bakSalt, berr := os.ReadFile(saltPath + ".pre-update"); berr == nil && len(bakSalt) >= 32 {
			_ = writeFileAtomicSync(saltPath, bakSalt, 0o600)
			return bakSalt, nil
		}
		// Genuinely first-time creation
		fresh := make([]byte, 32)
		if _, rerr := io.ReadFull(rand.Reader, fresh); rerr != nil {
			return nil, rerr
		}
		if werr := writeFileAtomicSync(saltPath, fresh, 0o600); werr != nil {
			return nil, werr
		}
		return fresh, nil
	}
	return nil, errors.New("无法读取 .vault.salt（可能被安全软件临时占用），已拒绝覆盖以保护现有密钥")
}

// deriveStableKey derives a 256-bit key tied to the local salt file (resilient to hostname/DHCP changes!).
func deriveStableKey(dataDir string, salt []byte) [32]byte {
	h := sha256.New()
	h.Write([]byte("quantpulse-vault-v2:"))
	h.Write([]byte(filepath.Clean(dataDir)))
	h.Write(salt)
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

// deriveLegacyHostnameKey reproduces the v1 key derivation (which included os.Hostname) for seamless migration.
func deriveLegacyHostnameKey(dataDir string, salt []byte) [32]byte {
	host, _ := os.Hostname()
	h := sha256.New()
	h.Write([]byte("quantpulse-vault-v1:"))
	h.Write([]byte(host))
	h.Write([]byte(":"))
	h.Write([]byte(dataDir))
	h.Write(salt)
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

func (v *Vault) Set(name, value string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if strings.TrimSpace(value) == "" {
		delete(v.secrets, name)
	} else {
		v.secrets[name] = value
	}
	return v.saveLocked()
}

func (v *Vault) Get(name string) string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.secrets[name]
}

func (v *Vault) Has(name string) bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return strings.TrimSpace(v.secrets[name]) != ""
}

func (v *Vault) Masked(name string) string {
	val := v.Get(name)
	return MaskSecret(val)
}

func MaskSecret(val string) string {
	val = strings.TrimSpace(val)
	if val == "" {
		return ""
	}
	if len(val) <= 8 {
		return "****"
	}
	return val[:4] + "••••" + val[len(val)-4:]
}

func (v *Vault) Delete(name string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.secrets, name)
	return v.saveLocked()
}

func decryptVaultBytes(raw []byte, key [32]byte) (map[string]string, error) {
	if len(raw) < 12 {
		return nil, errors.New("corrupt vault file")
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonceSize := gcm.NonceSize()
	if len(raw) < nonceSize {
		return nil, errors.New("vault payload truncated")
	}
	nonce, ciphertext := raw[:nonceSize], raw[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, err
	}
	data := make(map[string]string)
	if err := json.Unmarshal(plaintext, &data); err != nil {
		return nil, err
	}
	return data, nil
}

func (v *Vault) loadWithKeys(path string, primaryKey, legacyKey [32]byte) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if data, derr := decryptVaultBytes(raw, primaryKey); derr == nil {
		v.secrets = data
		return nil
	}
	// Transparent migration from v1 hostname-derived key -> v2 stable key
	data, lerr := decryptVaultBytes(raw, legacyKey)
	if lerr != nil {
		return lerr
	}
	v.secrets = data
	_ = v.saveLocked()
	return nil
}

func writeFileAtomicSync(dst string, data []byte, perm os.FileMode) error {
	tmp := dst + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	_ = f.Sync()
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	for i := 0; i < 5; i++ {
		if err := os.Rename(tmp, dst); err == nil {
			return nil
		}
		time.Sleep(time.Duration(25*(i+1)) * time.Millisecond)
	}
	_ = os.Remove(tmp)
	return os.WriteFile(dst, data, perm)
}

func (v *Vault) saveLocked() error {
	plaintext, err := json.Marshal(v.secrets)
	if err != nil {
		return err
	}
	block, err := aes.NewCipher(v.key[:])
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return err
	}
	sealed := gcm.Seal(nonce, nonce, plaintext, nil)
	if prev, perr := os.ReadFile(v.filePath); perr == nil && len(prev) >= 12 {
		_ = writeFileAtomicSync(v.filePath+".bak", prev, 0o600)
	}
	return writeFileAtomicSync(v.filePath, sealed, 0o600)
}
