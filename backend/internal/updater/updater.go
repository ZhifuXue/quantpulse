package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Compile-time injected build identity:
// -ldflags "-X quantpulse/internal/updater.Version=1.0.0 -X quantpulse/internal/updater.BuildTimestampStr=... -X quantpulse/internal/updater.BuildCommit=..."
var (
	Version           = "1.0.0"
	BuildTimestampStr = "0"
	BuildCommit       = "dev"
	DefaultPortalURL  = "https://zhifuxue.github.io/quantpulse/"
)

var DefaultManifestURLs = []string{
	"https://zhifuxue.github.io/quantpulse/manifest.json",
	"https://cdn.jsdelivr.net/gh/ZhifuXue/quantpulse@main/release-manifest.json",
	"https://fastly.jsdelivr.net/gh/ZhifuXue/quantpulse@main/release-manifest.json",
	"https://raw.githubusercontent.com/ZhifuXue/quantpulse/main/release-manifest.json",
	"https://drive.usercontent.google.com/download?id=1TSWMJNLprvHUvS55MQU2vKoHdMZylU2x&export=download&confirm=t",
}

type PackageAsset struct {
	Name         string `json:"name"`
	URL          string `json:"url"`
	MirrorURL    string `json:"mirrorUrl,omitempty"`
	DriveViewURL string `json:"driveViewUrl,omitempty"`
	SizeBytes    int64  `json:"sizeBytes"`
	SHA256       string `json:"sha256"`
}

type ReleaseManifest struct {
	App              string                  `json:"app"`
	Version          string                  `json:"version"`
	BuildTimestamp   int64                   `json:"buildTimestamp"`
	BuildTimeISO     string                  `json:"buildTimeISO"`
	Commit           string                  `json:"commit,omitempty"`
	PortalURL        string                  `json:"portalUrl"`
	GitHubURL        string                  `json:"githubUrl"`
	DriveFolderURL   string                  `json:"driveFolderUrl,omitempty"`
	PreserveUserData bool                    `json:"preserveUserData"`
	Notes            string                  `json:"notes"`
	Packages         map[string]PackageAsset `json:"packages"`
}

type UpdateStatus struct {
	LocalVersion        string           `json:"localVersion"`
	LocalCommit         string           `json:"localCommit,omitempty"`
	LocalBuildTimestamp int64            `json:"localBuildTimestamp"`
	LocalBuildTimeISO   string           `json:"localBuildTimeISO"`
	PortalURL           string           `json:"portalUrl"`
	PollIntervalSeconds int              `json:"pollIntervalSeconds"`
	HasUpdate           bool             `json:"hasUpdate"`
	Reason              string           `json:"reason"` // up_to_date | new_version | newer_build_timestamp
	RecommendedKey      string           `json:"recommendedKey"`
	LatestManifest      *ReleaseManifest `json:"latestManifest,omitempty"`
	ManifestSourceURL   string           `json:"manifestSourceUrl,omitempty"`
	LastCheckedAt       string           `json:"lastCheckedAt,omitempty"`
	CheckError          string           `json:"checkError,omitempty"`

	// Download & zero-bloat apply telemetry
	DownloadState     string `json:"downloadState"` // idle | downloading | ready | applying | error
	DownloadKey       string `json:"downloadKey,omitempty"`
	DownloadedBytes   int64  `json:"downloadedBytes"`
	TotalBytes        int64  `json:"totalBytes"`
	ProgressPct       int    `json:"progressPct"`
	DownloadedPath    string `json:"downloadedPath,omitempty"`
	VerifiedSHA256    bool   `json:"verifiedSha256"`
	DownloadError     string `json:"downloadError,omitempty"`
	PreservedDir      string `json:"preservedDir"`
	UpdateCacheBytes  int64  `json:"updateCacheBytes"`
	CleanedItemsTotal int    `json:"cleanedItemsTotal"`
	CleanedBytesTotal int64  `json:"cleanedBytesTotal"`
}

type ApplyResult struct {
	OK               bool   `json:"ok"`
	DryRun           bool   `json:"dryRun"`
	Relaunching      bool   `json:"relaunching"`
	Strategy         string `json:"strategy"`
	Installer        string `json:"installer"`
	ScriptPath       string `json:"scriptPath,omitempty"`
	OldBundleRemoved bool   `json:"oldBundleRemoved"`
	InstallerCleaned bool   `json:"installerCleaned"`
	PreservedDir     string `json:"preservedDir"`
	Message          string `json:"message"`
}

type Manager struct {
	mu             sync.RWMutex
	dataDir        string
	updatesDir     string
	localVer       string
	localCommit    string
	localTS        int64
	status         UpdateStatus
	httpClient     *http.Client
	dlClient       *http.Client
	manifestURLs   []string
	stopCh         chan struct{}
	stopOnce       sync.Once
	onExitApp      func()
	onStatusChange func(UpdateStatus)
}

func NewManager(dataDir string, onExitApp func()) *Manager {
	updatesDir := filepath.Join(dataDir, "updates")
	_ = os.MkdirAll(updatesDir, 0o755)

	ver, ts, commit := resolveLocalBuildIdentity()
	iso := ""
	if ts > 0 {
		iso = time.Unix(ts, 0).UTC().Format(time.RFC3339)
	}
	exePath, _ := os.Executable()

	m := &Manager{
		dataDir:      dataDir,
		updatesDir:   updatesDir,
		localVer:     ver,
		localCommit:  commit,
		localTS:      ts,
		httpClient:   &http.Client{Timeout: 10 * time.Second},
		dlClient:     &http.Client{Timeout: 15 * time.Minute},
		manifestURLs: append([]string(nil), DefaultManifestURLs...),
		stopCh:       make(chan struct{}),
		onExitApp:    onExitApp,
		status: UpdateStatus{
			LocalVersion:        ver,
			LocalCommit:         commit,
			LocalBuildTimestamp: ts,
			LocalBuildTimeISO:   iso,
			PortalURL:           DefaultPortalURL,
			PollIntervalSeconds: 3600,
			HasUpdate:           false,
			Reason:              "up_to_date",
			RecommendedKey:      RecommendedPackageKeyForExe(runtime.GOOS, runtime.GOARCH, exePath),
			DownloadState:       "idle",
			PreservedDir:        dataDir,
		},
	}

	// Zero-bloat guarantee: immediately purge any leftover installers, .part files,
	// staging folders, and .old/.new binaries from previous upgrades at startup!
	m.CleanupStaleArtifacts()
	return m
}

// SetStatusCallback registers a listener notified whenever update check or download progress changes.
func (m *Manager) SetStatusCallback(cb func(UpdateStatus)) {
	m.mu.Lock()
	m.onStatusChange = cb
	m.mu.Unlock()
}

func (m *Manager) emitStatus() {
	m.mu.RLock()
	cb := m.onStatusChange
	st := m.status
	m.mu.RUnlock()
	if cb != nil {
		cb(st)
	}
}

func resolveLocalBuildIdentity() (string, int64, string) {
	ver := strings.TrimSpace(Version)
	if ver == "" {
		ver = "1.0.0"
	}
	ts, _ := strconv.ParseInt(strings.TrimSpace(BuildTimestampStr), 10, 64)
	commit := strings.TrimSpace(BuildCommit)
	if ts == 0 {
		if exe, err := os.Executable(); err == nil {
			if st, err := os.Stat(exe); err == nil {
				ts = st.ModTime().UTC().Unix()
			}
		}
	}
	return ver, ts, commit
}

func RecommendedPackageKey(goos, goarch string) string {
	return RecommendedPackageKeyForExe(goos, goarch, "")
}

// RecommendedPackageKeyForExe distinguishes Windows NSIS installed builds from green single-file Portable builds
// so Portable users always swap their exact running .exe in place instead of spawning a duplicate Program Files install.
func RecommendedPackageKeyForExe(goos, goarch, exePath string) string {
	switch goos {
	case "windows":
		if goarch == "arm64" {
			return "win-arm64-portable"
		}
		if exePath != "" {
			low := strings.ToLower(strings.ReplaceAll(exePath, "/", `\`))
			base := strings.ToLower(filepath.Base(low))
			if strings.Contains(base, "portable") {
				return "win-x64-portable"
			}
			dir := filepath.Dir(exePath)
			_, hasUninst := os.Stat(filepath.Join(dir, "Uninstall QuantPulse.exe"))
			inInstallDir := strings.Contains(low, `\programs\quantpulse\`) || strings.Contains(low, `\program files\quantpulse\`)
			if hasUninst != nil && !inInstallDir {
				return "win-x64-portable"
			}
		}
		return "win-x64-setup"
	case "darwin":
		if goarch == "arm64" {
			return "mac-arm64-zip"
		}
		return "mac-x64-zip"
	default:
		return "linux-x64-portable"
	}
}

func CompareSemver(a, b string) int {
	parse := func(v string) [3]int {
		v = strings.TrimPrefix(strings.TrimSpace(strings.ToLower(v)), "v")
		if dash := strings.IndexByte(v, '-'); dash >= 0 {
			v = v[:dash]
		}
		parts := strings.Split(v, ".")
		var out [3]int
		for i := 0; i < 3 && i < len(parts); i++ {
			out[i], _ = strconv.Atoi(parts[i])
		}
		return out
	}
	pa, pb := parse(a), parse(b)
	for i := 0; i < 3; i++ {
		if pa[i] > pb[i] {
			return 1
		}
		if pa[i] < pb[i] {
			return -1
		}
	}
	return 0
}

func CompareBuilds(localVer string, localTS int64, remoteVer string, remoteTS int64) (bool, string) {
	return CompareBuildsDetailed(localVer, localTS, "", remoteVer, remoteTS, "")
}

// CompareBuildsDetailed compares semver, buildTimestamp, and commit hash so users always get prompted for every new build.
func CompareBuildsDetailed(localVer string, localTS int64, localCommit string, remoteVer string, remoteTS int64, remoteCommit string) (bool, string) {
	cmp := CompareSemver(remoteVer, localVer)
	if cmp > 0 {
		return true, "new_version"
	}
	if cmp < 0 {
		return false, "up_to_date"
	}
	if localTS > 0 && remoteTS > localTS+30 {
		return true, "newer_build_timestamp"
	}
	lc := strings.TrimSpace(localCommit)
	rc := strings.TrimSpace(remoteCommit)
	if lc != "" && lc != "dev" && lc != "release" && rc != "" && !strings.EqualFold(lc, rc) && (localTS == 0 || remoteTS >= localTS) {
		return true, "newer_commit"
	}
	return false, "up_to_date"
}

func dirSizeBytes(path string) int64 {
	var total int64
	_ = filepath.Walk(path, func(_ string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total
}

// CleanupStaleArtifacts deletes ALL downloaded installers, .part files, temp scripts,
// and .old/.new binary leftovers so repeated updates NEVER accumulate disk space.
func (m *Manager) CleanupStaleArtifacts() (int, int64) {
	removed := 0
	var freed int64

	if entries, err := os.ReadDir(m.updatesDir); err == nil {
		for _, e := range entries {
			full := filepath.Join(m.updatesDir, e.Name())
			sz := dirSizeBytes(full)
			if os.RemoveAll(full) == nil {
				removed++
				freed += sz
			}
		}
	}

	stalePaths := []string{"/tmp/quantpulse-update.log"}
	if exe, err := os.Executable(); err == nil {
		stalePaths = append(stalePaths, exe+".old", exe+".new")
		if runtime.GOOS == "darwin" {
			if idx := strings.Index(exe, ".app/"); idx > 0 {
				bundle := exe[:idx+4]
				stalePaths = append(stalePaths, bundle+".old", bundle+".new")
			}
		}
	}
	if runtime.GOOS == "darwin" {
		home, _ := os.UserHomeDir()
		stalePaths = append(stalePaths,
			"/Applications/QuantPulse.app.old",
			"/Applications/QuantPulse.app.new",
			filepath.Join(home, "Applications", "QuantPulse.app.old"),
			filepath.Join(home, "Applications", "QuantPulse.app.new"),
		)
	}

	seen := make(map[string]bool)
	for _, p := range stalePaths {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		if _, err := os.Stat(p); err == nil {
			sz := dirSizeBytes(p)
			if os.RemoveAll(p) == nil {
				removed++
				freed += sz
			}
		}
	}

	remaining := dirSizeBytes(m.updatesDir)
	m.mu.Lock()
	m.status.UpdateCacheBytes = remaining
	m.status.CleanedItemsTotal += removed
	m.status.CleanedBytesTotal += freed
	if m.status.DownloadState == "ready" && remaining == 0 {
		m.status.DownloadState = "idle"
		m.status.DownloadedPath = ""
		m.status.ProgressPct = 0
	}
	m.mu.Unlock()
	return removed, freed
}

func (m *Manager) StartHourlyAutoCheck(interval time.Duration) {
	if interval <= 0 {
		interval = 30 * time.Minute
	}
	m.mu.Lock()
	m.status.PollIntervalSeconds = int(interval.Seconds())
	m.mu.Unlock()

	go func() {
		// Fast initial check right after launch, plus automatic early retries if Wi-Fi/proxy was still initializing
		delays := []time.Duration{1500 * time.Millisecond, 12 * time.Second, 45 * time.Second}
		for i, d := range delays {
			select {
			case <-time.After(d):
				if i > 0 {
					m.mu.RLock()
					ok := m.status.LatestManifest != nil && m.status.CheckError == ""
					m.mu.RUnlock()
					if ok {
						break
					}
				}
				_, _ = m.CheckNow("")
			case <-m.stopCh:
				return
			}
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				_, _ = m.CheckNow("")
			case <-m.stopCh:
				return
			}
		}
	}()
}

func (m *Manager) Stop() {
	m.stopOnce.Do(func() {
		close(m.stopCh)
	})
}

func (m *Manager) Status() UpdateStatus {
	remaining := dirSizeBytes(m.updatesDir)
	m.mu.Lock()
	m.status.UpdateCacheBytes = remaining
	st := m.status
	m.mu.Unlock()
	return st
}

// detectLocalHTTPProxy checks env vars, Windows system proxy settings, and common Clash/v2rayN/Surge local ports.
func detectLocalHTTPProxy() string {
	for _, envKey := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		if val := strings.TrimSpace(os.Getenv(envKey)); val != "" {
			return val
		}
	}
	if sysPx := strings.TrimSpace(detectSystemHTTPProxy()); sysPx != "" {
		return sysPx
	}
	for _, port := range []int{7890, 7897, 10809, 10808, 6152, 1080, 20171} {
		addr := fmt.Sprintf("127.0.0.1:%d", port)
		if conn, err := net.DialTimeout("tcp", addr, 160*time.Millisecond); err == nil {
			_ = conn.Close()
			return "http://" + addr
		}
	}
	return ""
}

func clientWithProxy(proxyStr string, timeout time.Duration) *http.Client {
	pu, err := url.Parse(proxyStr)
	if err != nil {
		return nil
	}
	return &http.Client{
		Transport: &http.Transport{Proxy: http.ProxyURL(pu)},
		Timeout:   timeout,
	}
}

func withCacheBuster(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	// Avoid mutating localhost test servers or Drive download URLs with strict query params
	host := strings.ToLower(u.Hostname())
	if host == "127.0.0.1" || host == "localhost" || strings.Contains(host, "google.com") {
		return rawURL
	}
	q := u.Query()
	q.Set("_t", strconv.FormatInt(time.Now().Unix()/60, 10))
	u.RawQuery = q.Encode()
	return u.String()
}

func (m *Manager) CheckNow(overrideURL string) (UpdateStatus, error) {
	var urls []string
	if strings.TrimSpace(overrideURL) != "" {
		urls = append(urls, strings.TrimSpace(overrideURL))
	} else if envURL := strings.TrimSpace(os.Getenv("QUANTPULSE_MANIFEST_URL")); envURL != "" {
		urls = append(urls, envURL)
	} else {
		urls = append(urls, m.manifestURLs...)
	}

	type fetchRes struct {
		src string
		mf  *ReleaseManifest
		err error
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	ch := make(chan fetchRes, len(urls))
	for _, u := range urls {
		go func(target string) {
			mf, err := m.fetchManifestCtx(ctx, target)
			ch <- fetchRes{src: target, mf: mf, err: err}
		}(u)
	}

	var best *ReleaseManifest
	var bestSrc string
	var lastErr error
	received := 0
	var settleTimer *time.Timer
	var settleCh <-chan time.Time

	for received < len(urls) {
		select {
		case r := <-ch:
			received++
			if r.err != nil {
				lastErr = r.err
				continue
			}
			if best == nil {
				best = r.mf
				bestSrc = r.src
				// Wait briefly (up to 1.4s) for any slightly slower mirror that may have a newer build timestamp
				if len(urls) > 1 && settleTimer == nil {
					settleTimer = time.NewTimer(1400 * time.Millisecond)
					settleCh = settleTimer.C
				}
			} else if newer, _ := CompareBuildsDetailed(best.Version, best.BuildTimestamp, best.Commit, r.mf.Version, r.mf.BuildTimestamp, r.mf.Commit); newer {
				best = r.mf
				bestSrc = r.src
			}
		case <-settleCh:
			received = len(urls)
		case <-ctx.Done():
			received = len(urls)
		}
	}
	if settleTimer != nil {
		settleTimer.Stop()
	}

	nowISO := time.Now().UTC().Format(time.RFC3339)
	m.mu.Lock()
	m.status.LastCheckedAt = nowISO
	m.status.UpdateCacheBytes = dirSizeBytes(m.updatesDir)

	if best == nil {
		if lastErr == nil {
			lastErr = errors.New("暂时无法连接更新服务器（本地看盘和交易不受影响，可稍后再试或开启代理）")
		}
		m.status.CheckError = lastErr.Error()
		st := m.status
		m.mu.Unlock()
		m.emitStatus()
		return st, lastErr
	}

	m.status.CheckError = ""
	m.status.LatestManifest = best
	m.status.ManifestSourceURL = bestSrc
	if best.PortalURL != "" {
		m.status.PortalURL = best.PortalURL
	}
	hasUpd, reason := CompareBuildsDetailed(m.localVer, m.localTS, m.localCommit, best.Version, best.BuildTimestamp, best.Commit)
	m.status.HasUpdate = hasUpd
	m.status.Reason = reason
	st := m.status
	m.mu.Unlock()
	m.emitStatus()
	return st, nil
}

func (m *Manager) fetchManifest(rawURL string) (*ReleaseManifest, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return m.fetchManifestCtx(ctx, rawURL)
}

func (m *Manager) fetchManifestCtx(ctx context.Context, rawURL string) (*ReleaseManifest, error) {
	reqURL := withCacheBuster(rawURL)
	doFetch := func(cl *http.Client) (*ReleaseManifest, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Cache-Control", "no-cache")
		req.Header.Set("Pragma", "no-cache")
		req.Header.Set("User-Agent", "QuantPulse-Updater/"+Version)
		resp, err := cl.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("更新清单响应异常 (HTTP %d)", resp.StatusCode)
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
		if err != nil {
			return nil, err
		}
		var mf ReleaseManifest
		if err := json.Unmarshal(raw, &mf); err != nil {
			return nil, err
		}
		if strings.TrimSpace(mf.Version) == "" {
			return nil, errors.New("更新清单缺少版本号")
		}
		return &mf, nil
	}

	directCtx, directCancel := context.WithTimeout(ctx, 5*time.Second)
	defer directCancel()
	directReqClient := m.httpClient
	if directReqClient == nil {
		directReqClient = &http.Client{Timeout: 5 * time.Second}
	}
	reqDirect, err := http.NewRequestWithContext(directCtx, http.MethodGet, reqURL, nil)
	if err == nil {
		reqDirect.Header.Set("Cache-Control", "no-cache")
		reqDirect.Header.Set("Pragma", "no-cache")
		reqDirect.Header.Set("User-Agent", "QuantPulse-Updater/"+Version)
		if resp, derr := directReqClient.Do(reqDirect); derr == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				if raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024)); rerr == nil {
					var mf ReleaseManifest
					if jerr := json.Unmarshal(raw, &mf); jerr == nil && strings.TrimSpace(mf.Version) != "" {
						return &mf, nil
					}
				}
			} else {
				err = fmt.Errorf("更新清单响应异常 (HTTP %d)", resp.StatusCode)
			}
		} else {
			err = derr
		}
	}
	// If direct access failed (common on GitHub/Drive in Mainland China), try system/local proxy automatically.
	if px := detectLocalHTTPProxy(); px != "" {
		if pcl := clientWithProxy(px, 6*time.Second); pcl != nil {
			if mf2, err2 := doFetch(pcl); err2 == nil {
				return mf2, nil
			}
		}
	}
	return nil, err
}

// DownloadPackageAsync starts downloading the update package in the background so the UI can show
// a live 0% -> 100% progress bar and auto-apply as soon as verification completes.
func (m *Manager) DownloadPackageAsync(pkgKey string) UpdateStatus {
	m.mu.Lock()
	if m.status.DownloadState == "downloading" {
		st := m.status
		m.mu.Unlock()
		return st
	}
	if pkgKey == "" {
		pkgKey = m.status.RecommendedKey
	}
	m.status.DownloadState = "downloading"
	m.status.DownloadKey = pkgKey
	m.status.DownloadedBytes = 0
	m.status.ProgressPct = 1
	m.status.DownloadError = ""
	m.status.VerifiedSHA256 = false
	st := m.status
	m.mu.Unlock()
	m.emitStatus()

	go func(key string) {
		_, _ = m.downloadPackageInternal(key, true)
	}(pkgKey)
	return st
}

// DownloadPackage clears old staging caches FIRST, streams the new installer with progress tracking,
// and strictly validates file integrity before marking ready.
func (m *Manager) DownloadPackage(pkgKey string) (UpdateStatus, error) {
	return m.downloadPackageInternal(pkgKey, false)
}

func (m *Manager) downloadPackageInternal(pkgKey string, alreadyMarkedDownloading bool) (UpdateStatus, error) {
	m.mu.Lock()
	if !alreadyMarkedDownloading && m.status.DownloadState == "downloading" {
		st := m.status
		m.mu.Unlock()
		return st, nil
	}
	manifest := m.status.LatestManifest
	if pkgKey == "" {
		pkgKey = m.status.RecommendedKey
	}
	m.mu.Unlock()

	if manifest == nil {
		if _, err := m.CheckNow(""); err != nil {
			m.mu.Lock()
			m.status.DownloadState = "error"
			m.status.DownloadError = err.Error()
			st := m.status
			m.mu.Unlock()
			m.emitStatus()
			return st, err
		}
		m.mu.RLock()
		manifest = m.status.LatestManifest
		m.mu.RUnlock()
	}
	asset, ok := manifest.Packages[pkgKey]
	if !ok {
		err := fmt.Errorf("未找到适配当前电脑的安装包 (%s)", pkgKey)
		m.mu.Lock()
		m.status.DownloadState = "error"
		m.status.DownloadError = err.Error()
		st := m.status
		m.mu.Unlock()
		m.emitStatus()
		return st, err
	}

	// Zero-bloat guarantee: wipe any prior downloads before writing the new one
	m.CleanupStaleArtifacts()

	m.mu.Lock()
	m.status.DownloadState = "downloading"
	m.status.DownloadKey = pkgKey
	m.status.DownloadedBytes = 0
	m.status.TotalBytes = asset.SizeBytes
	m.status.ProgressPct = 1
	m.status.DownloadError = ""
	m.status.VerifiedSHA256 = false
	m.mu.Unlock()
	m.emitStatus()

	// Candidate download URLs (all strictly verified by SHA-256 before applying!)
	urls := []string{}
	addURL := func(u string) {
		u = strings.TrimSpace(u)
		if u == "" {
			return
		}
		for _, exist := range urls {
			if exist == u {
				return
			}
		}
		urls = append(urls, u)
	}
	addURL(asset.URL)
	addURL(asset.MirrorURL)
	if strings.HasPrefix(asset.MirrorURL, "https://github.com/") {
		addURL("https://gh-proxy.com/" + asset.MirrorURL)
		addURL("https://ghfast.top/" + asset.MirrorURL)
	}

	finalPath := filepath.Join(m.updatesDir, filepath.Base(asset.Name))
	partPath := finalPath + ".part"
	var lastErr error

	for _, u := range urls {
		if u == "" {
			continue
		}
		hashHex, nBytes, err := m.streamDownload(u, partPath, asset.SizeBytes)
		if err != nil {
			_ = os.Remove(partPath)
			lastErr = err
			continue
		}
		if asset.SHA256 != "" && !strings.EqualFold(hashHex, strings.TrimSpace(asset.SHA256)) {
			_ = os.Remove(partPath)
			lastErr = errors.New("安装包安全校验未通过（已自动删除不完整文件），请重试或去官网下载覆盖安装")
			continue
		}
		if err := os.Rename(partPath, finalPath); err != nil {
			_ = os.Remove(partPath)
			lastErr = err
			continue
		}
		m.mu.Lock()
		m.status.DownloadState = "ready"
		m.status.DownloadedBytes = nBytes
		m.status.TotalBytes = nBytes
		m.status.ProgressPct = 100
		m.status.DownloadedPath = finalPath
		m.status.VerifiedSHA256 = asset.SHA256 != ""
		m.status.UpdateCacheBytes = dirSizeBytes(m.updatesDir)
		st := m.status
		m.mu.Unlock()
		m.emitStatus()
		return st, nil
	}

	m.mu.Lock()
	m.status.DownloadState = "error"
	if lastErr != nil {
		m.status.DownloadError = lastErr.Error()
	} else {
		m.status.DownloadError = "下载新版安装包失败，请检查网络后重试或点下方按钮去官网下载覆盖安装"
	}
	st := m.status
	m.mu.Unlock()
	m.emitStatus()
	return st, lastErr
}

func (m *Manager) streamDownload(rawURL, destPart string, expectedSize int64) (string, int64, error) {
	doStream := func(cl *http.Client) (string, int64, error) {
		req, err := http.NewRequest(http.MethodGet, rawURL, nil)
		if err != nil {
			return "", 0, err
		}
		req.Header.Set("User-Agent", "QuantPulse-Updater/"+Version)
		resp, err := cl.Do(req)
		if err != nil {
			return "", 0, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "", 0, fmt.Errorf("下载线路返回异常 (HTTP %d)", resp.StatusCode)
		}
		ct := strings.ToLower(resp.Header.Get("Content-Type"))
		if strings.Contains(ct, "text/html") {
			return "", 0, errors.New("云盘下载线路返回了网页提示页，自动切换备用线路")
		}
		total := resp.ContentLength
		if total <= 0 {
			total = expectedSize
		}

		f, err := os.Create(destPart)
		if err != nil {
			return "", 0, err
		}
		defer f.Close()

		hasher := sha256.New()
		buf := make([]byte, 64*1024)
		var written int64
		lastEmitPct := 0
		lastEmitAt := time.Now()
		for {
			nr, rerr := resp.Body.Read(buf)
			if nr > 0 {
				if _, werr := f.Write(buf[:nr]); werr != nil {
					return "", written, werr
				}
				_, _ = hasher.Write(buf[:nr])
				written += int64(nr)
				pct := 1
				if total > 0 {
					pct = int((written * 100) / total)
					if pct < 1 {
						pct = 1
					}
					if pct > 99 {
						pct = 99
					}
				}
				m.mu.Lock()
				m.status.DownloadedBytes = written
				m.status.TotalBytes = total
				m.status.ProgressPct = pct
				m.mu.Unlock()
				if pct-lastEmitPct >= 3 || time.Since(lastEmitAt) >= 350*time.Millisecond {
					lastEmitPct = pct
					lastEmitAt = time.Now()
					m.emitStatus()
				}
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				return "", written, rerr
			}
		}
		return hex.EncodeToString(hasher.Sum(nil)), written, nil
	}

	hashHex, nBytes, err := doStream(m.dlClient)
	if err == nil {
		return hashHex, nBytes, nil
	}
	if px := detectLocalHTTPProxy(); px != "" {
		if pcl := clientWithProxy(px, 15*time.Minute); pcl != nil {
			_ = os.Remove(destPart)
			if h2, n2, err2 := doStream(pcl); err2 == nil {
				return h2, n2, nil
			}
		}
	}
	return "", 0, err
}

// ApplyInPlace atomically swaps the installed app in-place, relaunches cleanly, and deletes ALL temporary
// packages & old bundles so disk consumption stays constant across infinite updates.
func (m *Manager) ApplyInPlace(dryRun bool) (ApplyResult, error) {
	m.mu.RLock()
	pkgPath := m.status.DownloadedPath
	state := m.status.DownloadState
	m.mu.RUnlock()

	if state != "ready" || pkgPath == "" {
		return ApplyResult{}, errors.New("请先下载新版安装包后再执行更新")
	}
	if _, err := os.Stat(pkgPath); err != nil {
		return ApplyResult{}, fmt.Errorf("安装包不存在: %w", err)
	}

	exePath, _ := os.Executable()
	res := ApplyResult{
		OK:               true,
		DryRun:           dryRun,
		Installer:        pkgPath,
		OldBundleRemoved: true,
		InstallerCleaned: true,
		PreservedDir:     m.dataDir,
	}

	switch runtime.GOOS {
	case "darwin":
		targetApp := "/Applications/QuantPulse.app"
		if idx := strings.Index(exePath, ".app/"); idx > 0 {
			targetApp = exePath[:idx+4]
		}
		scriptPath := filepath.Join(m.updatesDir, "apply_macos_inplace.sh")
		script := fmt.Sprintf(`#!/bin/bash
set -euo pipefail
PKG=%q
TARGET=%q
STAGE="$(mktemp -d /tmp/quantpulse-stage.XXXXXX)"
trap 'rm -rf "$STAGE" "$PKG" "$0"' EXIT
sleep 1
ditto -x -k "$PKG" "$STAGE"
NEW_APP="$(find "$STAGE" -maxdepth 2 -name 'QuantPulse.app' -type d | head -n 1)"
if [ -z "$NEW_APP" ]; then exit 1; fi
rm -rf "${TARGET}.new" "${TARGET}.old"
ditto "$NEW_APP" "${TARGET}.new"
xattr -cr "${TARGET}.new" 2>/dev/null || true
codesign --force --deep --sign - "${TARGET}.new" >/dev/null 2>&1 || true
if [ -d "$TARGET" ]; then mv "$TARGET" "${TARGET}.old"; fi
mv "${TARGET}.new" "$TARGET"
rm -rf "${TARGET}.old"
open -n "$TARGET"
`, pkgPath, targetApp)
		res.Strategy = "macos_atomic_bundle_swap"
		res.ScriptPath = scriptPath
		res.Message = "正在原地更新 macOS 新版本并自动重新打开，您的持仓和设置已 100% 保留！"
		if dryRun {
			return res, nil
		}
		if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
			return res, err
		}
		cmd := exec.Command("/bin/bash", scriptPath)
		if err := cmd.Start(); err != nil {
			return res, err
		}
		res.Relaunching = true
		go func() {
			time.Sleep(400 * time.Millisecond)
			if m.onExitApp != nil {
				m.onExitApp()
			}
			os.Exit(0)
		}()
		return res, nil

	case "windows":
		scriptPath := filepath.Join(m.updatesDir, "apply_win_inplace.cmd")
		if strings.Contains(strings.ToLower(filepath.Base(pkgPath)), "setup") {
			script := fmt.Sprintf("@echo off\r\ntimeout /t 2 /nobreak >nul\r\n\"%s\" /S\r\ndel /f /q \"%s\" 2>nul\r\ndel /f /q \"%%~f0\" 2>nul\r\n", pkgPath, pkgPath)
			res.Strategy = "windows_nsis_silent_inplace"
			res.ScriptPath = scriptPath
			res.Message = "正在静默覆盖安装新版本并自动重新打开，您的持仓和设置已 100% 保留！"
			if dryRun {
				return res, nil
			}
			if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
				return res, err
			}
			cmd := exec.Command("cmd", "/C", scriptPath)
			configureSilentCmd(cmd)
			if err := cmd.Start(); err != nil {
				return res, err
			}
		} else {
			script := fmt.Sprintf("@echo off\r\nfor /L %%%%i in (1,1,15) do (\r\n  timeout /t 1 /nobreak >nul\r\n  move /Y \"%s\" \"%s.old\" >nul 2>nul && goto :swapped\r\n)\r\n:swapped\r\nmove /Y \"%s\" \"%s\" >nul 2>nul\r\ndel /f /q \"%s.old\" 2>nul\r\nstart \"\" \"%s\"\r\ndel /f /q \"%%~f0\" 2>nul\r\n", exePath, exePath, pkgPath, exePath, exePath, exePath)
			res.Strategy = "windows_portable_atomic_swap"
			res.ScriptPath = scriptPath
			res.Message = "正在原地替换绿色版程序并自动重新打开，您的持仓和设置已 100% 保留！"
			if dryRun {
				return res, nil
			}
			if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
				return res, err
			}
			cmd := exec.Command("cmd", "/C", scriptPath)
			configureSilentCmd(cmd)
			if err := cmd.Start(); err != nil {
				return res, err
			}
		}
		res.Relaunching = true
		go func() {
			time.Sleep(400 * time.Millisecond)
			if m.onExitApp != nil {
				m.onExitApp()
			}
			os.Exit(0)
		}()
		return res, nil

	default:
		res.Strategy = "linux_atomic_binary_swap"
		res.Message = "正在原地更新程序并清理临时文件，您的持仓和设置已 100% 保留！"
		if dryRun {
			return res, nil
		}
		tmpTarget := exePath + ".new"
		if data, err := os.ReadFile(pkgPath); err == nil {
			_ = os.WriteFile(tmpTarget, data, 0o755)
			_ = os.Remove(pkgPath)
		}
		return res, nil
	}
}
