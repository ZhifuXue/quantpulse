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
)

// Vault stores API keys and broker secrets encrypted at rest with AES-256-GCM.
// Plaintext secrets are NEVER returned to HTTP clients; only masked previews are exposed.
type Vault struct {
	mu       sync.RWMutex
	filePath string
	key      [32]byte
	secrets  map[string]string
}

func New(dataDir string) (*Vault, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	v := &Vault{
		filePath: filepath.Join(dataDir, "vault.enc"),
		key:      deriveMachineKey(dataDir),
		secrets:  make(map[string]string),
	}
	if err := v.load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		bak := v.filePath + ".corrupt"
		_ = os.Rename(v.filePath, bak)
		v.secrets = make(map[string]string)
	}
	return v, nil
}

// deriveMachineKey creates a deterministic per-machine+per-user 256-bit key stored in a 0600 salt file.
func deriveMachineKey(dataDir string) [32]byte {
	saltPath := filepath.Join(dataDir, ".vault.salt")
	salt, err := os.ReadFile(saltPath)
	if err != nil || len(salt) < 32 {
		salt = make([]byte, 32)
		_, _ = io.ReadFull(rand.Reader, salt)
		_ = os.WriteFile(saltPath, salt, 0o600)
	}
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

func (v *Vault) load() error {
	raw, err := os.ReadFile(v.filePath)
	if err != nil {
		return err
	}
	if len(raw) < 12 {
		return errors.New("corrupt vault file")
	}
	block, err := aes.NewCipher(v.key[:])
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	nonceSize := gcm.NonceSize()
	if len(raw) < nonceSize {
		return errors.New("vault payload truncated")
	}
	nonce, ciphertext := raw[:nonceSize], raw[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return err
	}
	data := make(map[string]string)
	if err := json.Unmarshal(plaintext, &data); err != nil {
		return err
	}
	v.secrets = data
	return nil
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
	tmp := v.filePath + ".tmp"
	if err := os.WriteFile(tmp, sealed, 0o600); err != nil {
		return err
	}
	for i := 0; i < 5; i++ {
		if err := os.Rename(tmp, v.filePath); err == nil {
			return nil
		}
	}
	_ = os.Remove(tmp)
	return os.WriteFile(v.filePath, sealed, 0o600)
}
