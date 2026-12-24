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

func TestWindowsPortableVsSetupDetectionAndAsyncDownload(t *testing.T) {
	if got := RecommendedPackageKeyForExe("windows", "amd64", `C:\Users\Alice\Desktop\QuantPulse-Portable-1.0.0-Windows-x64.exe`); got != "win-x64-portable" {
		t.Fatalf("expected win-x64-portable for desktop portable exe, got %s", got)
	}
	if got := RecommendedPackageKeyForExe("windows", "amd64", `C:\Users\Alice\AppData\Local\Programs\QuantPulse\QuantPulse.exe`); got != "win-x64-setup" {
		t.Fatalf("expected win-x64-setup for installed setup exe, got %s", got)
	}
	if got := RecommendedPackageKeyForExe("windows", "arm64", `C:\QuantPulse.exe`); got != "win-arm64-portable" {
		t.Fatalf("expected win-arm64-portable, got %s", got)
	}

	payload := []byte("QUANTPULSE-ASYNC-UPDATE-BINARY-PAYLOAD-OK")
	sum := sha256.Sum256(payload)
	validSHA := hex.EncodeToString(sum[:])

	var srvURL string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			_ = json.NewEncoder(w).Encode(ReleaseManifest{
				App:            "QuantPulse",
				Version:        "9.9.9",
				BuildTimestamp: 2000000000,
				Packages: map[string]PackageAsset{
					"win-x64-portable": {
						Name:      "QuantPulse-Portable-9.9.9-Windows-x64.exe",
						URL:       srvURL + "/html-interstitial",
						MirrorURL: srvURL + "/real-binary.exe",
						SizeBytes: int64(len(payload)),
						SHA256:    validSHA,
					},
				},
			})
		case "/html-interstitial":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<html><body>Google Drive virus scan interstitial</body></html>"))
		case "/real-binary.exe":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(payload)
		}
	}))
	defer ts.Close()
	srvURL = ts.URL

	mgr := NewManager(t.TempDir(), nil)
	done := make(chan UpdateStatus, 1)
	mgr.SetStatusCallback(func(st UpdateStatus) {
		if st.DownloadState == "ready" || st.DownloadState == "error" {
			select {
			case done <- st:
			default:
			}
		}
	})
	if _, err := mgr.CheckNow(srvURL + "/manifest.json"); err != nil {
		t.Fatal(err)
	}
	st0 := mgr.DownloadPackageAsync("win-x64-portable")
	if st0.DownloadState != "downloading" {
		t.Fatalf("expected immediate downloading state, got %+v", st0)
	}
	finalSt := <-done
	if finalSt.DownloadState != "ready" || !finalSt.VerifiedSHA256 || finalSt.ProgressPct != 100 {
		t.Fatalf("expected async fallback from HTML interstitial to mirror binary to succeed, got %+v", finalSt)
	}
}

func TestParallelManifestRaceAndCommitDetection(t *testing.T) {
	if has, reason := CompareBuildsDetailed("1.0.0", 1798000000, "02a7a7f", "1.0.0", 1798000010, "99ff11a"); !has || reason != "newer_commit" {
		t.Fatalf("expected newer_commit update detection, got has=%v reason=%s", has, reason)
	}
	if has, _ := CompareBuildsDetailed("1.0.0", 1798000000, "02a7a7f", "1.0.0", 1798000000, "02a7a7f"); has {
		t.Fatalf("identical build should not trigger update")
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bad":
			w.WriteHeader(http.StatusBadGateway)
		case "/stale":
			_ = json.NewEncoder(w).Encode(ReleaseManifest{
				App:            "QuantPulse",
				Version:        "1.0.0",
				BuildTimestamp: 1798000000,
				Commit:         "old1111",
			})
		case "/fresh":
			_ = json.NewEncoder(w).Encode(ReleaseManifest{
				App:            "QuantPulse",
				Version:        "1.0.0",
				BuildTimestamp: 1799000000,
				Commit:         "new9999",
				Notes:          "最新自动弹窗构建",
			})
		}
	}))
	defer ts.Close()

	mgr := NewManager(t.TempDir(), nil)
	mgr.localVer = "1.0.0"
	mgr.localTS = 1798000000
	mgr.localCommit = "old1111"
	mgr.manifestURLs = []string{ts.URL + "/bad", ts.URL + "/stale", ts.URL + "/fresh"}

	st, err := mgr.CheckNow("")
	if err != nil {
		t.Fatalf("parallel CheckNow failed: %v", err)
	}
	if !st.HasUpdate || st.LatestManifest == nil || st.LatestManifest.Commit != "new9999" {
		t.Fatalf("expected freshest mirror to win and set HasUpdate=true, got %+v", st)
	}
}


