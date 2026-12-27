package syspriv

import (
	"os"
	"path/filepath"
	"testing"
)

func TestJoinWindowsArgsAndCanWriteDir(t *testing.T) {
	got := JoinWindowsArgs([]string{"--port=18890", "--data-dir", `C:\Users\张三\App Data\QuantPulse`, "--elevated-handoff"})
	want := `--port=18890 --data-dir "C:\Users\张三\App Data\QuantPulse" --elevated-handoff`
	if got != want {
		t.Fatalf("JoinWindowsArgs = %q, want %q", got, want)
	}

	tmp := t.TempDir()
	if !CanWriteDir(tmp) {
		t.Fatalf("expected temp dir %s to be writable", tmp)
	}
	if CanWriteDir(filepath.Join(tmp, "nonexistent-dir-xyz")) {
		t.Fatalf("expected non-existent dir not to report writable")
	}

	// Verify read-only dir returns false (when not root)
	if os.Geteuid() != 0 {
		ro := filepath.Join(tmp, "readonly")
		if err := os.MkdirAll(ro, 0o555); err == nil {
			defer os.Chmod(ro, 0o755)
			if CanWriteDir(ro) {
				t.Fatalf("expected read-only dir %s to return CanWriteDir=false", ro)
			}
		}
	}

	st := CurrentStatus()
	if st.OS == "" {
		t.Fatalf("expected non-empty OS in CurrentStatus")
	}
}
