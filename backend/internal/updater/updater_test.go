package updater

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestZeroBloatSequentialUpdatesAndTamperRejection(t *testing.T) {
	payload := []byte("QUANTPULSE-BINARY-V1.0.1-SIMULATED-PAYLOAD-DATA-1234567890")
	sum := sha256.Sum256(payload)
	validSHA := hex.EncodeToString(sum[:])

	var serveBadSHA bool
	var srvURL string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			sha := validSHA
			if serveBadSHA {
				sha = "0000000000000000000000000000000000000000000000000000000000000000"
			}
			_ = json.NewEncoder(w).Encode(ReleaseManifest{
				App:            "QuantPulse",
				Version:        "9.9.9",
				BuildTimestamp: 2000000000,
				Packages: map[string]PackageAsset{
					"test-pkg": {
						Name:      "QuantPulse-9.9.9.zip",
						URL:       srvURL + "/pkg.zip",
						SizeBytes: int64(len(payload)),
						SHA256:    sha,
					},
				},
			})
		case "/pkg.zip":
			_, _ = w.Write(payload)
		}
	}))
	defer ts.Close()
	srvURL = ts.URL

	dir := t.TempDir()
	mgr := NewManager(dir, nil)

	// 1. Tampered SHA-256 MUST be rejected and automatically deleted (0 bytes residual)
	serveBadSHA = true
	if _, err := mgr.CheckNow(srvURL + "/manifest.json"); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.DownloadPackage("test-pkg"); err == nil {
		t.Fatal("expected SHA-256 mismatch error")
	}
	if st := mgr.Status(); st.UpdateCacheBytes != 0 {
		t.Fatalf("tampered download must leave 0 residual bytes, got %d", st.UpdateCacheBytes)
	}

	// 2. Run 5 sequential download + dry-run apply + cleanup cycles and assert ZERO disk bloat!
	serveBadSHA = false
	for cycle := 1; cycle <= 5; cycle++ {
		st, err := mgr.CheckNow(srvURL + "/manifest.json")
		if err != nil || !st.HasUpdate || st.Reason != "new_version" {
			t.Fatalf("cycle %d check failed: err=%v st=%+v", cycle, err, st)
		}
		dl, err := mgr.DownloadPackage("test-pkg")
		if err != nil || !dl.VerifiedSHA256 || dl.UpdateCacheBytes != int64(len(payload)) {
			t.Fatalf("cycle %d download failed: err=%v dl=%+v", cycle, err, dl)
		}
		applyRes, err := mgr.ApplyInPlace(true)
		if err != nil || !applyRes.OK || !applyRes.InstallerCleaned {
			t.Fatalf("cycle %d apply dry-run failed: err=%v res=%+v", cycle, err, applyRes)
		}
		// Simulate post-restart startup garbage collection
		mgr.CleanupStaleArtifacts()
		if after := mgr.Status(); after.UpdateCacheBytes != 0 {
			t.Fatalf("cycle %d leaked disk space: %d bytes remain", cycle, after.UpdateCacheBytes)
		}
	}
}
