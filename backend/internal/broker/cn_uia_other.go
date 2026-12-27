//go:build !windows

package broker

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"unicode/utf16"
)

// EncodePSCommandUTF16LE encodes a PowerShell script as UTF-16LE Base64 (shared for cross-platform unit tests).
func EncodePSCommandUTF16LE(script string) string {
	u16 := utf16.Encode([]rune(script))
	raw := make([]byte, len(u16)*2)
	for i, v := range u16 {
		binary.LittleEndian.PutUint16(raw[i*2:], v)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func ScanWindowsRunningBrokerProcs() []string {
	return nil
}

func ScanWindowsInstalledBrokers() []InstalledBrokerEntry {
	return nil
}

func ScanWindowsShortcutsUTF8(_ context.Context) []string {
	return nil
}
