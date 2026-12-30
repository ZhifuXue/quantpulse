package updater

import (
	"archive/tar"
	"compress/gzip"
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
	"sync/atomic"
	"time"

	"quantpulse/internal/syspriv"
)

// Compile-time injected build identity:
// -ldflags "-X quantpulse/internal/updater.Version=1.1.0 -X quantpulse/internal/updater.BuildTimestampStr=... -X quantpulse/internal/updater.BuildCommit=..."
var (
	Version           = "1.5.10"
	BuildTimestampStr = "0"
	BuildCommit       = "dev"
	DefaultPortalURL  = "https://zhifuxue.github.io/quantpulse/"
)

var DefaultManifestURLs = []string{
	"https://zhifuxue.github.io/quantpulse/manifest.json",
	"https://cdn.jsdelivr.net/gh/ZhifuXue/quantpulse@main/release-manifest.json",
	"https://fastly.jsdelivr.net/gh/ZhifuXue/quantpulse@main/release-manifest.json",
	"https://gcore.jsdelivr.net/gh/ZhifuXue/quantpulse@main/release-manifest.json",
	"https://gh-proxy.org/https://raw.githubusercontent.com/ZhifuXue/quantpulse/main/release-manifest.json",
	"https://gh-proxy.com/https://raw.githubusercontent.com/ZhifuXue/quantpulse/main/release-manifest.json",
	"https://raw.githubusercontent.com/ZhifuXue/quantpulse/main/release-manifest.json",
	"https://drive.usercontent.google.com/download?id=1TSWMJNLprvHUvS55MQU2vKoHdMZylU2x&export=download&confirm=t",
}

type PackageAsset struct {
	Name         string   `json:"name"`
	URL          string   `json:"url"`
	MirrorURL    string   `json:"mirrorUrl,omitempty"`
	FallbackURLs []string `json:"fallbackUrls,omitempty"`
	DriveURL     string   `json:"driveUrl,omitempty"`
	DriveViewURL string   `json:"driveViewUrl,omitempty"`
	SizeBytes    int64    `json:"sizeBytes"`
	SHA256       string   `json:"sha256"`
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
	Reason              string           `json:"reason"` // up_to_date | new_version | newer_build_timestamp | newer_commit
	RecommendedKey      string           `json:"recommendedKey"`
	LatestManifest      *ReleaseManifest `json:"latestManifest,omitempty"`
	ManifestSourceURL   string           `json:"manifestSourceUrl,omitempty"`
	LastCheckedAt       string           `json:"lastCheckedAt,omitempty"`
	CheckError          string           `json:"checkError,omitempty"`

	// Download & zero-bloat apply telemetry
	DownloadState         string `json:"downloadState"`           // idle | downloading | ready | applying | error
	DownloadPhase         string `json:"downloadPhase,omitempty"` // idle | connecting | downloading | verifying | ready | applying | error
	DownloadKey           string `json:"downloadKey,omitempty"`
	DownloadSource        string `json:"downloadSource,omitempty"`
	DownloadSpeedBps      int64  `json:"downloadSpeedBps"`
	DownloadAttempt       int    `json:"downloadAttempt"`
	DownloadAttemptsTotal int    `json:"downloadAttemptsTotal"`
	DownloadedBytes       int64  `json:"downloadedBytes"`
	TotalBytes            int64  `json:"totalBytes"`
	ProgressPct           int    `json:"progressPct"`
	DownloadedPath        string `json:"downloadedPath,omitempty"`
	VerifiedSHA256        bool   `json:"verifiedSha256"`
	DownloadError         string `json:"downloadError,omitempty"`
	PreservedDir          string `json:"preservedDir"`
	UpdateCacheBytes      int64  `json:"updateCacheBytes"`
	CleanedItemsTotal     int    `json:"cleanedItemsTotal"`
	CleanedBytesTotal     int64  `json:"cleanedBytesTotal"`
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
	NeedsElevation   bool   `json:"needsElevation,omitempty"`
	ElevationReason  string `json:"elevationReason,omitempty"`
	UserCancelled    bool   `json:"userCancelled,omitempty"`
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
	manifestURLs   []string
	stopCh         chan struct{}
	stopOnce       sync.Once
	dlCancel       context.CancelFunc
	onExitApp      func()
	onStatusChange func(UpdateStatus)
	relaunchPort   int
	relaunchArgs   []string
	// Tunable timeouts (overridable in unit tests)
	connectTimeout time.Duration
	stallTimeout   time.Duration
}

// SetRelaunchOptions records the active loopback port and CLI flags (--port/--data-dir/--serve-only)
// so post-update OTA relaunch scripts restore the exact same runtime configuration and probe the right health port.
func (m *Manager) SetRelaunchOptions(port int, args []string) {
	m.mu.Lock()
	if port > 0 {
		m.relaunchPort = port
	}
	m.relaunchArgs = append([]string(nil), args...)
	m.mu.Unlock()
}

func newTunedTransport(proxyURL *url.URL, dialTimeout, tlsTimeout, headerTimeout time.Duration, disableCompression bool) *http.Transport {
	tr := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   dialTimeout,
			KeepAlive: 15 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   tlsTimeout,
		ResponseHeaderTimeout: headerTimeout,
		ExpectContinueTimeout: 2 * time.Second,
		IdleConnTimeout:       30 * time.Second,
		DisableCompression:    disableCompression,
		ForceAttemptHTTP2:     true,
	}
	if proxyURL != nil {
		tr.Proxy = http.ProxyURL(proxyURL)
	}
	return tr
}

func newManifestClient(proxyStr string) *http.Client {
	var pu *url.URL
	if proxyStr != "" {
		var err error
		pu, err = url.Parse(proxyStr)
		if err != nil {
			return nil
		}
	}
	return &http.Client{
		Transport: newTunedTransport(pu, 4*time.Second, 4*time.Second, 6*time.Second, false),
		Timeout:   8 * time.Second,
	}
}

func newStreamClient(proxyStr string, connectTimeout time.Duration) *http.Client {
	if connectTimeout <= 0 {
		connectTimeout = 8 * time.Second
	}
	var pu *url.URL
	if proxyStr != "" {
		var err error
		pu, err = url.Parse(proxyStr)
		if err != nil {
			return nil
		}
	}
	return &http.Client{
		Transport: newTunedTransport(pu, connectTimeout, connectTimeout, connectTimeout+3*time.Second, true),
		// Overall timeout is governed by context + active stall watchdog so slow links never hit an arbitrary wall
		// while blocked/stalled links fail over in seconds.
		Timeout: 0,
	}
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
		dataDir:        dataDir,
		updatesDir:     updatesDir,
		localVer:       ver,
		localCommit:    commit,
		localTS:        ts,
		httpClient:     newManifestClient(""),
		manifestURLs:   append([]string(nil), DefaultManifestURLs...),
		stopCh:         make(chan struct{}),
		onExitApp:      onExitApp,
		connectTimeout: 7 * time.Second,
		stallTimeout:   15 * time.Second,
		status: UpdateStatus{
			LocalVersion:        ver,
			LocalCommit:         commit,
			LocalBuildTimestamp: ts,
			LocalBuildTimeISO:   iso,
			PortalURL:           DefaultPortalURL,
			PollIntervalSeconds: 1800,
			HasUpdate:           false,
			Reason:              "up_to_date",
			RecommendedKey:      RecommendedPackageKeyForExe(runtime.GOOS, runtime.GOARCH, exePath),
			DownloadState:       "idle",
			DownloadPhase:       "idle",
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
		ver = "1.1.0"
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
	if lc != "" && lc != "dev" && lc != "release" && rc != "" && rc != "main" && rc != "release" &&
		!strings.EqualFold(lc, rc) && (localTS == 0 || remoteTS >= localTS) {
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
		m.status.DownloadPhase = "idle"
		m.status.DownloadedPath = ""
		m.status.ProgressPct = 0
		m.status.DownloadSpeedBps = 0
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
	m.CancelDownload()
	m.stopOnce.Do(func() {
		close(m.stopCh)
	})
}

// CancelDownload aborts an active update download and cleans up temporary .part files immediately.
func (m *Manager) CancelDownload() UpdateStatus {
	m.mu.Lock()
	cancel := m.dlCancel
	m.dlCancel = nil
	wasDownloading := m.status.DownloadState == "downloading"
	if wasDownloading {
		m.status.DownloadState = "idle"
		m.status.DownloadPhase = "idle"
		m.status.DownloadSpeedBps = 0
		m.status.DownloadedBytes = 0
		m.status.ProgressPct = 0
		m.status.DownloadSource = ""
		m.status.DownloadError = ""
	}
	st := m.status
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if wasDownloading {
		m.emitStatus()
	}
	return st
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

func withCacheBuster(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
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

	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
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
				// Wait briefly (up to 1.4s) for any slightly slower mirror that may have a newer build/version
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
			lastErr = errors.New("暂时无法连接更新服务器（本地看盘和交易不受影响，可稍后再试）")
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
	doFetch := func(cl *http.Client, fctx context.Context) (*ReleaseManifest, error) {
		req, err := http.NewRequestWithContext(fctx, http.MethodGet, reqURL, nil)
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
		directReqClient = newManifestClient("")
	}
	mf, err := doFetch(directReqClient, directCtx)
	if err == nil {
		return mf, nil
	}
	if px := detectLocalHTTPProxy(); px != "" {
		if pcl := newManifestClient(px); pcl != nil {
			if mf2, err2 := doFetch(pcl, ctx); err2 == nil {
				return mf2, nil
			}
		}
	}
	return nil, err
}

// DownloadPackageAsync starts downloading the update package in the background so the UI can show
// a live 0% -> 100% progress bar + real-time speed and auto-apply as soon as verification completes.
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
	var totalBytes int64
	if m.status.LatestManifest != nil {
		if a, ok := m.status.LatestManifest.Packages[pkgKey]; ok {
			totalBytes = a.SizeBytes
		}
	}
	m.status.DownloadState = "downloading"
	m.status.DownloadPhase = "connecting"
	m.status.DownloadKey = pkgKey
	m.status.DownloadSource = "正在并发测速选择最快线路..."
	m.status.DownloadSpeedBps = 0
	m.status.DownloadAttempt = 1
	m.status.DownloadAttemptsTotal = 0
	m.status.DownloadedBytes = 0
	m.status.TotalBytes = totalBytes
	m.status.ProgressPct = 0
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

// DownloadPackage clears old staging caches FIRST, races all reachable CDN/mirror routes,
// streams the fastest binary with live progress & speed, and strictly validates SHA-256 before marking ready.
func (m *Manager) DownloadPackage(pkgKey string) (UpdateStatus, error) {
	return m.downloadPackageInternal(pkgKey, false)
}

type downloadCandidate struct {
	rawURL   string
	label    string
	proxyURL string
}

func friendlyDownloadRoute(rawURL string, viaProxy bool) string {
	low := strings.ToLower(rawURL)
	label := "高速更新线路"
	switch {
	case strings.Contains(low, "cdn.jsdelivr.net"):
		label = "国内高速线路 1"
	case strings.Contains(low, "fastly.jsdelivr.net"):
		label = "国内高速线路 2"
	case strings.Contains(low, "gcore.jsdelivr.net"):
		label = "国内高速线路 3"
	case strings.Contains(low, "testingcf.jsdelivr.net") || strings.Contains(low, "quantil.jsdelivr.net"):
		label = "国内高速加速线路"
	case strings.Contains(low, "gh-proxy.org"):
		label = "国内备用镜像 1"
	case strings.Contains(low, "gh-proxy.com"):
		label = "国内备用镜像 2"
	case strings.Contains(low, "raw.githubusercontent.com") || strings.Contains(low, "github.com"):
		label = "海外官方线路"
	case strings.Contains(low, "drive.usercontent.google.com") || strings.Contains(low, "drive.google.com"):
		label = "云盘直连线路"
	case strings.Contains(low, "127.0.0.1") || strings.Contains(low, "localhost"):
		label = "本地更新源"
	}
	if viaProxy {
		label += "（经本地代理）"
	}
	return label
}

func isOverseasBlockedHost(rawURL string) bool {
	low := strings.ToLower(rawURL)
	return strings.Contains(low, "drive.google.com") ||
		strings.Contains(low, "drive.usercontent.google.com") ||
		strings.Contains(low, "raw.githubusercontent.com") ||
		strings.Contains(low, "github.com")
}

func buildDownloadCandidates(asset PackageAsset, localProxy string) []downloadCandidate {
	var rawURLs []string
	seen := make(map[string]bool)
	addRaw := func(u string) {
		u = strings.TrimSpace(u)
		if u == "" || seen[u] {
			return
		}
		// Skip drive.google.com/uc links because Google strips confirm=t and returns an HTML interstitial
		if strings.Contains(strings.ToLower(u), "drive.google.com/uc") {
			return
		}
		seen[u] = true
		rawURLs = append(rawURLs, u)
	}

	addRaw(asset.URL)
	addRaw(asset.MirrorURL)
	for _, fu := range asset.FallbackURLs {
		addRaw(fu)
	}
	addRaw(asset.DriveURL)

	// Automatically synthesize China accelerator mirrors for any raw GitHub URL not already proxied
	for _, u := range append([]string(nil), rawURLs...) {
		if strings.HasPrefix(u, "https://raw.githubusercontent.com/") || strings.HasPrefix(u, "https://github.com/") {
			addRaw("https://gh-proxy.org/" + u)
			addRaw("https://gh-proxy.com/" + u)
		}
	}

	out := make([]downloadCandidate, 0, len(rawURLs)+2)
	for _, u := range rawURLs {
		out = append(out, downloadCandidate{
			rawURL: u,
			label:  friendlyDownloadRoute(u, false),
		})
	}
	if localProxy != "" {
		// Also include proxied routes for overseas sources (e.g. GitHub/Drive when user runs Clash/v2rayN)
		for _, u := range rawURLs {
			if isOverseasBlockedHost(u) && !strings.Contains(strings.ToLower(u), "gh-proxy") {
				out = append(out, downloadCandidate{
					rawURL:   u,
					label:    friendlyDownloadRoute(u, true),
					proxyURL: localProxy,
				})
			}
		}
	}
	return out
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
	dlCtx, dlCancel := context.WithCancel(context.Background())
	m.dlCancel = dlCancel
	m.mu.Unlock()

	defer func() {
		dlCancel()
		m.mu.Lock()
		m.dlCancel = nil
		m.mu.Unlock()
	}()

	if manifest == nil {
		if _, err := m.CheckNow(""); err != nil {
			m.mu.Lock()
			m.status.DownloadState = "error"
			m.status.DownloadPhase = "error"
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
		m.status.DownloadPhase = "error"
		m.status.DownloadError = err.Error()
		st := m.status
		m.mu.Unlock()
		m.emitStatus()
		return st, err
	}

	// Zero-bloat guarantee: wipe any prior downloads before writing the new one
	m.CleanupStaleArtifacts()

	localProxy := detectLocalHTTPProxy()
	candidates := buildDownloadCandidates(asset, localProxy)
	if len(candidates) == 0 {
		err := errors.New("更新清单里没有可用的下载链接，请去官网下载新版覆盖安装")
		m.mu.Lock()
		m.status.DownloadState = "error"
		m.status.DownloadPhase = "error"
		m.status.DownloadError = err.Error()
		st := m.status
		m.mu.Unlock()
		m.emitStatus()
		return st, err
	}

	m.mu.Lock()
	m.status.DownloadState = "downloading"
	m.status.DownloadPhase = "connecting"
	m.status.DownloadKey = pkgKey
	m.status.DownloadSource = fmt.Sprintf("正在并发测速 %d 条高速线路...", minInt(len(candidates), 4))
	m.status.DownloadSpeedBps = 0
	m.status.DownloadAttempt = 1
	m.status.DownloadAttemptsTotal = len(candidates)
	m.status.DownloadedBytes = 0
	m.status.TotalBytes = asset.SizeBytes
	m.status.ProgressPct = 0
	m.status.DownloadError = ""
	m.status.VerifiedSHA256 = false
	m.mu.Unlock()
	m.emitStatus()

	finalPath := filepath.Join(m.updatesDir, filepath.Base(asset.Name))
	partPath := finalPath + ".part"
	var lastErr error
	tried := make([]bool, len(candidates))

	// Phase 1: Race the top candidates in parallel (up to 4) so the fastest reachable mirror starts streaming in <1s!
	raceCount := minInt(len(candidates), 4)
	if raceCount >= 1 {
		idx, resp, cancelReq, rerr := m.raceFastestStream(dlCtx, candidates[:raceCount])
		if rerr == nil && resp != nil {
			tried[idx] = true
			cand := candidates[idx]
			hashHex, nBytes, serr := m.consumeStream(dlCtx, resp, cancelReq, cand.label, partPath, asset.SizeBytes)
			if serr == nil {
				if err := m.finalizeDownload(partPath, finalPath, hashHex, asset.SHA256, nBytes); err == nil {
					return m.Status(), nil
				} else {
					lastErr = err
				}
			} else {
				_ = os.Remove(partPath)
				lastErr = serr
			}
		} else if rerr != nil {
			lastErr = rerr
		}
		if dlCtx.Err() != nil {
			_ = os.Remove(partPath)
			return m.Status(), dlCtx.Err()
		}
	}

	// Phase 2: Sequential failover across any remaining candidates (including proxied overseas mirrors / Drive)
	attemptNum := 1
	for i, cand := range candidates {
		if tried[i] {
			continue
		}
		if dlCtx.Err() != nil {
			_ = os.Remove(partPath)
			return m.Status(), dlCtx.Err()
		}
		attemptNum++
		m.mu.Lock()
		m.status.DownloadPhase = "connecting"
		m.status.DownloadSource = cand.label
		m.status.DownloadAttempt = minInt(attemptNum, len(candidates))
		m.status.DownloadSpeedBps = 0
		m.status.DownloadedBytes = 0
		m.status.ProgressPct = 0
		m.mu.Unlock()
		m.emitStatus()

		resp, cancelReq, oerr := m.openStreamCandidate(dlCtx, cand)
		if oerr != nil {
			lastErr = oerr
			continue
		}
		hashHex, nBytes, serr := m.consumeStream(dlCtx, resp, cancelReq, cand.label, partPath, asset.SizeBytes)
		if serr != nil {
			_ = os.Remove(partPath)
			lastErr = serr
			continue
		}
		if err := m.finalizeDownload(partPath, finalPath, hashHex, asset.SHA256, nBytes); err != nil {
			lastErr = err
			continue
		}
		return m.Status(), nil
	}

	if dlCtx.Err() != nil {
		_ = os.Remove(partPath)
		return m.Status(), dlCtx.Err()
	}

	m.mu.Lock()
	m.status.DownloadState = "error"
	m.status.DownloadPhase = "error"
	m.status.DownloadSpeedBps = 0
	if lastErr != nil {
		m.status.DownloadError = lastErr.Error()
	} else {
		m.status.DownloadError = "所有更新线路均未能连通，请检查网络后重试，或点下方按钮去官网下载覆盖安装"
	}
	st := m.status
	m.mu.Unlock()
	m.emitStatus()
	return st, lastErr
}

func (m *Manager) finalizeDownload(partPath, finalPath, hashHex, expectedSHA string, nBytes int64) error {
	m.mu.Lock()
	m.status.DownloadPhase = "verifying"
	m.status.ProgressPct = 99
	m.mu.Unlock()
	m.emitStatus()

	expected := strings.TrimSpace(expectedSHA)
	if expected == "" {
		_ = os.Remove(partPath)
		return errors.New("更新清单缺少安装包 SHA-256 校验值，已拒绝安装未校验文件")
	}
	if !strings.EqualFold(hashHex, expected) {
		_ = os.Remove(partPath)
		return errors.New("安装包完整性校验未通过（已自动删除不完整文件），正在切换备用线路")
	}
	if err := os.Rename(partPath, finalPath); err != nil {
		_ = os.Remove(partPath)
		return err
	}
	m.mu.Lock()
	m.status.DownloadState = "ready"
	m.status.DownloadPhase = "ready"
	m.status.DownloadedBytes = nBytes
	m.status.TotalBytes = nBytes
	m.status.ProgressPct = 100
	m.status.DownloadSpeedBps = 0
	m.status.DownloadedPath = finalPath
	m.status.VerifiedSHA256 = expectedSHA != ""
	m.status.UpdateCacheBytes = dirSizeBytes(m.updatesDir)
	m.mu.Unlock()
	m.emitStatus()
	return nil
}

func (m *Manager) openStreamCandidate(parentCtx context.Context, cand downloadCandidate) (*http.Response, context.CancelFunc, error) {
	reqCtx, cancel := context.WithCancel(parentCtx)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, cand.rawURL, nil)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "QuantPulse-Updater/"+Version)
	req.Header.Set("Accept", "application/octet-stream, */*")

	cl := newStreamClient(cand.proxyURL, m.connectTimeout)
	if cl == nil {
		cancel()
		return nil, nil, errors.New("代理地址无效")
	}
	// Guard the initial connect + response-header phase with a tight timeout so blocked hosts never hang.
	headerDone := make(chan struct{})
	go func() {
		t := time.NewTimer(m.connectTimeout + 4*time.Second)
		defer t.Stop()
		select {
		case <-headerDone:
		case <-t.C:
			cancel()
		case <-parentCtx.Done():
		}
	}()

	resp, err := cl.Do(req)
	close(headerDone)
	if err != nil {
		cancel()
		return nil, nil, fmt.Errorf("%s 连接失败: %w", cand.label, err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		cancel()
		return nil, nil, fmt.Errorf("%s 返回异常 (HTTP %d)", cand.label, resp.StatusCode)
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/html") {
		_ = resp.Body.Close()
		cancel()
		return nil, nil, fmt.Errorf("%s 返回了网页提示页而非安装包", cand.label)
	}
	return resp, cancel, nil
}

// raceFastestStream opens all candidates in parallel and returns the FIRST one that responds
// with HTTP 200 and a valid non-HTML stream, immediately cancelling all slower racers.
func (m *Manager) raceFastestStream(parentCtx context.Context, cands []downloadCandidate) (int, *http.Response, context.CancelFunc, error) {
	if len(cands) == 1 {
		resp, cancel, err := m.openStreamCandidate(parentCtx, cands[0])
		return 0, resp, cancel, err
	}

	type raceOutcome struct {
		idx    int
		resp   *http.Response
		cancel context.CancelFunc
		err    error
	}

	raceCtx, raceCancel := context.WithCancel(parentCtx)
	defer raceCancel()

	var winnerClaimed atomic.Bool
	ch := make(chan raceOutcome, len(cands))
	for i, c := range cands {
		go func(idx int, cand downloadCandidate) {
			// Each racer's request uses a context tied to parentCtx (NOT raceCtx) so the winner stays alive
			// after we cancel raceCtx for all losing racers!
			reqCtx, reqCancel := context.WithCancel(parentCtx)
			// Cancel this racer if another racer wins BEFORE headers arrive
			stopWatch := context.AfterFunc(raceCtx, func() {
				if !winnerClaimed.Load() {
					reqCancel()
				}
			})

			req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, cand.rawURL, nil)
			if err != nil {
				stopWatch()
				reqCancel()
				ch <- raceOutcome{idx: idx, err: err}
				return
			}
			req.Header.Set("User-Agent", "QuantPulse-Updater/"+Version)
			req.Header.Set("Accept", "application/octet-stream, */*")

			cl := newStreamClient(cand.proxyURL, m.connectTimeout)
			if cl == nil {
				stopWatch()
				reqCancel()
				ch <- raceOutcome{idx: idx, err: errors.New("代理地址无效")}
				return
			}

			headerTimer := time.AfterFunc(m.connectTimeout+4*time.Second, reqCancel)
			resp, err := cl.Do(req)
			headerTimer.Stop()
			stopWatch()

			if err != nil {
				reqCancel()
				ch <- raceOutcome{idx: idx, err: fmt.Errorf("%s 连接失败: %w", cand.label, err)}
				return
			}
			if resp.StatusCode != http.StatusOK {
				_ = resp.Body.Close()
				reqCancel()
				ch <- raceOutcome{idx: idx, err: fmt.Errorf("%s 返回异常 (HTTP %d)", cand.label, resp.StatusCode)}
				return
			}
			ct := strings.ToLower(resp.Header.Get("Content-Type"))
			if strings.Contains(ct, "text/html") {
				_ = resp.Body.Close()
				reqCancel()
				ch <- raceOutcome{idx: idx, err: fmt.Errorf("%s 返回了网页提示页", cand.label)}
				return
			}

			if winnerClaimed.CompareAndSwap(false, true) {
				ch <- raceOutcome{idx: idx, resp: resp, cancel: reqCancel}
			} else {
				_ = resp.Body.Close()
				reqCancel()
				ch <- raceOutcome{idx: idx, err: context.Canceled}
			}
		}(i, c)
	}

	var lastErr error
	for received := 0; received < len(cands); received++ {
		res := <-ch
		if res.err == nil && res.resp != nil {
			// Cancel remaining racers cleanly without cancelling the winner's reqCtx
			raceCancel()
			// Drain remaining goroutines asynchronously so nothing blocks
			rem := len(cands) - received - 1
			if rem > 0 {
				go func(n int) {
					for k := 0; k < n; k++ {
						r2 := <-ch
						if r2.resp != nil {
							_ = r2.resp.Body.Close()
						}
						if r2.cancel != nil {
							r2.cancel()
						}
					}
				}(rem)
			}
			return res.idx, res.resp, res.cancel, nil
		}
		if res.err != nil && !errors.Is(res.err, context.Canceled) {
			lastErr = res.err
		}
	}
	return -1, nil, nil, lastErr
}

func (m *Manager) consumeStream(
	parentCtx context.Context,
	resp *http.Response,
	cancelReq context.CancelFunc,
	sourceLabel, destPart string,
	expectedSize int64,
) (string, int64, error) {
	defer resp.Body.Close()
	defer cancelReq()

	total := resp.ContentLength
	if total <= 0 {
		total = expectedSize
	}

	f, err := os.Create(destPart)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()

	m.mu.Lock()
	m.status.DownloadPhase = "downloading"
	m.status.DownloadSource = sourceLabel
	m.status.TotalBytes = total
	m.status.DownloadedBytes = 0
	m.status.ProgressPct = 1
	m.status.DownloadSpeedBps = 0
	m.mu.Unlock()
	m.emitStatus()

	// Stall watchdog: if no bytes arrive for stallTimeout, abort this stream so we failover immediately.
	stallTimeout := m.stallTimeout
	if stallTimeout <= 0 {
		stallTimeout = 15 * time.Second
	}
	var lastReadUnixNano atomic.Int64
	lastReadUnixNano.Store(time.Now().UnixNano())
	var stalled atomic.Bool
	watchDone := make(chan struct{})
	go func() {
		checkEvery := stallTimeout / 3
		if checkEvery < 100*time.Millisecond {
			checkEvery = 100 * time.Millisecond
		}
		if checkEvery > 2*time.Second {
			checkEvery = 2 * time.Second
		}
		tk := time.NewTicker(checkEvery)
		defer tk.Stop()
		for {
			select {
			case <-watchDone:
				return
			case <-parentCtx.Done():
				cancelReq()
				return
			case <-tk.C:
				idle := time.Since(time.Unix(0, lastReadUnixNano.Load()))
				if idle >= stallTimeout {
					stalled.Store(true)
					cancelReq()
					return
				}
			}
		}
	}()
	defer close(watchDone)

	hasher := sha256.New()
	buf := make([]byte, 64*1024)
	var written int64
	lastEmitPct := 0
	lastEmitAt := time.Now()
	speedWindowStart := time.Now()
	var speedWindowBytes int64
	var smoothedBps int64

	for {
		nr, rerr := resp.Body.Read(buf)
		if nr > 0 {
			now := time.Now()
			lastReadUnixNano.Store(now.UnixNano())
			if _, werr := f.Write(buf[:nr]); werr != nil {
				return "", written, werr
			}
			_, _ = hasher.Write(buf[:nr])
			written += int64(nr)
			speedWindowBytes += int64(nr)

			if dt := now.Sub(speedWindowStart).Seconds(); dt >= 0.35 {
				inst := int64(float64(speedWindowBytes) / dt)
				if smoothedBps == 0 {
					smoothedBps = inst
				} else {
					smoothedBps = (smoothedBps*6 + inst*4) / 10
				}
				speedWindowStart = now
				speedWindowBytes = 0
			}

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
			m.status.DownloadSpeedBps = smoothedBps
			m.mu.Unlock()
			if pct-lastEmitPct >= 1 || time.Since(lastEmitAt) >= 200*time.Millisecond {
				lastEmitPct = pct
				lastEmitAt = now
				m.emitStatus()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			if stalled.Load() {
				return "", written, fmt.Errorf("%s 下载卡顿超时，自动切换备用线路", sourceLabel)
			}
			return "", written, rerr
		}
	}
	return hex.EncodeToString(hasher.Sum(nil)), written, nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// resolveMacTargetApp returns a writable, persistent .app destination (escaping read-only AppTranslocation / DMG mounts).
func resolveMacTargetApp(exePath string) string {
	targetApp := "/Applications/QuantPulse.app"
	if idx := strings.Index(exePath, ".app/"); idx > 0 {
		cand := exePath[:idx+4]
		if !strings.Contains(cand, "/AppTranslocation/") && !strings.HasPrefix(cand, "/Volumes/") {
			targetApp = cand
		}
	}
	return targetApp
}

// ApplyInPlace atomically swaps the installed app in-place with rollback protection, relaunches cleanly,
// and deletes temporary packages only AFTER verifying the new binary exists so the user NEVER sees "应用程序不存在".
func (m *Manager) ApplyInPlace(dryRun bool) (ApplyResult, error) {
	m.mu.RLock()
	pkgPath := m.status.DownloadedPath
	state := m.status.DownloadState
	relaunchPort := m.relaunchPort
	relaunchArgs := append([]string(nil), m.relaunchArgs...)
	m.mu.RUnlock()
	if relaunchPort <= 0 {
		relaunchPort = 18890
	}

	if state != "ready" || pkgPath == "" {
		return ApplyResult{}, errors.New("请先下载新版安装包后再执行更新")
	}
	pkgInfo, err := os.Stat(pkgPath)
	if err != nil || pkgInfo.Size() == 0 {
		return ApplyResult{}, fmt.Errorf("安装包不存在或不完整: %v", err)
	}
	expectedSize := pkgInfo.Size()

	exePath, _ := os.Executable()
	if resolved, rerr := filepath.EvalSymlinks(exePath); rerr == nil && resolved != "" {
		exePath = resolved
	}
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
		targetApp := resolveMacTargetApp(exePath)
		scriptPath := filepath.Join(m.updatesDir, "apply_macos_inplace.sh")
		script := buildMacApplyScriptWithOpts(pkgPath, targetApp, os.Getpid(), relaunchPort, relaunchArgs)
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
		configureDetachedUpdateCmd(cmd)
		if err := cmd.Start(); err != nil {
			return res, err
		}
		res.Relaunching = true
		go func() {
			time.Sleep(700 * time.Millisecond)
			if m.onExitApp != nil {
				m.onExitApp()
			}
			os.Exit(0)
		}()
		return res, nil

	case "windows":
		isSetup := strings.Contains(strings.ToLower(filepath.Base(pkgPath)), "setup")
		scriptPath := filepath.Join(m.updatesDir, "apply_win_inplace.ps1")
		psScript := buildWindowsApplyScriptPS1WithOpts(pkgPath, exePath, isSetup, os.Getpid(), expectedSize, relaunchPort, relaunchArgs)
		if isSetup {
			res.Strategy = "windows_nsis_silent_inplace"
			res.Message = "正在静默覆盖安装新版本并自动重新打开，您的持仓和设置已 100% 保留！"
		} else {
			res.Strategy = "windows_portable_atomic_swap"
			res.Message = "正在原地替换绿色版程序并自动重新打开，您的持仓和设置已 100% 保留！"
		}
		res.ScriptPath = scriptPath
		if dryRun {
			return res, nil
		}
		// Write UTF-8 with BOM so Windows PowerShell 5.1 reads Chinese usernames & folder paths with 100% accuracy!
		utf8BOM := append([]byte{0xEF, 0xBB, 0xBF}, []byte(psScript)...)
		if err := os.WriteFile(scriptPath, utf8BOM, 0o755); err != nil {
			return res, err
		}
		// Never silently fail when installed in a protected system folder (e.g. C:\Program Files\QuantPulse)!
		// Automatically request Windows Administrator permission (UAC prompt) so the update completes cleanly.
		needAdmin := !syspriv.CanWriteDir(filepath.Dir(exePath)) && !syspriv.IsCurrentProcessAdmin()
		if needAdmin {
			launched, cancelled, uerr := syspriv.RunElevatedPowerShellFile(scriptPath)
			if launched {
				res.Message = "已获得管理员授权，正在原地更新程序并自动重新打开，您的持仓和设置已 100% 保留！"
				res.Relaunching = true
				go func() {
					time.Sleep(700 * time.Millisecond)
					if m.onExitApp != nil {
						m.onExitApp()
					}
					os.Exit(0)
				}()
				return res, nil
			}
			res.OK = false
			res.NeedsElevation = true
			res.UserCancelled = cancelled
			res.ElevationReason = fmt.Sprintf("当前程序位于系统保护目录（%s），原地升级需要 Windows 管理员权限。", filepath.Dir(exePath))
			if cancelled {
				res.Message = "您取消了 Windows 管理员权限弹窗，升级未开始；请重新点击「立即升级」并在系统提示中点「是」。"
				return res, nil
			}
			res.Message = fmt.Sprintf("向系统申请管理员权限失败（%v），请点击「申请管理员权限重启」后再点升级。", uerr)
			return res, nil
		}
		cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-ExecutionPolicy", "Bypass", "-File", scriptPath)
		configureDetachedUpdateCmd(cmd)
		if err := cmd.Start(); err != nil {
			// Rare fallback if PowerShell is disabled by corporate GPO: UTF-8 chcp 65001 batch with rollback guard
			cmdPath := filepath.Join(m.updatesDir, "apply_win_inplace.cmd")
			cmdScript := buildWindowsApplyScriptWithOpts(pkgPath, exePath, isSetup, relaunchArgs)
			if werr := os.WriteFile(cmdPath, []byte(cmdScript), 0o755); werr != nil {
				return res, err
			}
			res.ScriptPath = cmdPath
			fb := exec.Command("cmd.exe", "/C", cmdPath)
			configureDetachedUpdateCmd(fb)
			if ferr := fb.Start(); ferr != nil {
				return res, ferr
			}
		}
		res.Relaunching = true
		go func() {
			time.Sleep(700 * time.Millisecond)
			if m.onExitApp != nil {
				m.onExitApp()
			}
			os.Exit(0)
		}()
		return res, nil

	default:
		res.Strategy = "linux_atomic_binary_swap"
		res.Message = "正在原地更新程序并自动重新打开，您的持仓和设置已 100% 保留！"
		if dryRun {
			return res, nil
		}
		if !syspriv.CanWriteDir(filepath.Dir(exePath)) && !syspriv.IsCurrentProcessAdmin() {
			res.OK = false
			res.NeedsElevation = true
			res.ElevationReason = fmt.Sprintf("当前目录（%s）无写入权限，原地替换程序需要管理员权限。", filepath.Dir(exePath))
			res.Message = res.ElevationReason
			return res, nil
		}
		tmpTarget := exePath + ".new"
		if strings.HasSuffix(strings.ToLower(pkgPath), ".tar.gz") {
			if err := extractLinuxTarGzBinary(pkgPath, tmpTarget); err != nil {
				return res, err
			}
		} else {
			data, rerr := os.ReadFile(pkgPath)
			if rerr != nil {
				return res, rerr
			}
			if werr := os.WriteFile(tmpTarget, data, 0o755); werr != nil {
				return res, werr
			}
		}
		stNew, serr := os.Stat(tmpTarget)
		if serr != nil || stNew.Size() == 0 {
			_ = os.Remove(tmpTarget)
			return res, errors.New("解压后的新版本文件不完整，已自动中止更新并保留旧版本")
		}
		oldPath := exePath + ".old"
		_ = os.Remove(oldPath)
		if err := os.Rename(exePath, oldPath); err != nil {
			_ = os.Remove(tmpTarget)
			return res, fmt.Errorf("无法备份旧程序: %w", err)
		}
		if err := os.Rename(tmpTarget, exePath); err != nil {
			_ = os.Rename(oldPath, exePath)
			_ = os.Remove(tmpTarget)
			return res, fmt.Errorf("替换新程序失败（已自动回滚旧版本）: %w", err)
		}
		_ = os.Remove(oldPath)
		_ = os.Remove(pkgPath)

		if m.onExitApp != nil {
			scriptPath := filepath.Join(m.updatesDir, "relaunch_linux_inplace.sh")
			shArgs := make([]string, 0, len(relaunchArgs)+1)
			shArgs = append(shArgs, "--elevated-handoff")
			for _, a := range relaunchArgs {
				if a != "" && a != "--elevated-handoff" {
					shArgs = append(shArgs, a)
				}
			}
			var quoted []string
			for _, a := range shArgs {
				quoted = append(quoted, "'" + strings.ReplaceAll(a, "'", `'\''`) + "'")
			}
			oldPID := os.Getpid()
			shExe := "'" + strings.ReplaceAll(exePath, "'", `'\''`) + "'"
			shScript := fmt.Sprintf("#!/bin/sh\nfor _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do\n  kill -0 %d 2>/dev/null || break\n  sleep 0.25\ndone\nrm -f \"$0\"\nnohup %s %s >/dev/null 2>&1 </dev/null &\n",
				oldPID, shExe, strings.Join(quoted, " "))
			if werr := os.WriteFile(scriptPath, []byte(shScript), 0o755); werr == nil {
				cmd := exec.Command("/bin/sh", scriptPath)
				configureDetachedUpdateCmd(cmd)
				if cmd.Start() == nil {
					res.ScriptPath = scriptPath
					res.Relaunching = true
					go func() {
						time.Sleep(700 * time.Millisecond)
						m.onExitApp()
						os.Exit(0)
					}()
				}
			}
		}
		return res, nil
	}
}

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func psArgArrayLiteral(args []string) string {
	all := make([]string, 0, len(args)+1)
	all = append(all, "--elevated-handoff")
	for _, a := range args {
		if a != "" && a != "--elevated-handoff" {
			all = append(all, a)
		}
	}
	quoted := make([]string, len(all))
	for i, a := range all {
		quoted[i] = psQuote(a)
	}
	return "@(" + strings.Join(quoted, ", ") + ")"
}

func buildWindowsApplyScriptPS1(pkgPath, exePath string, isSetup bool, oldPID int, expectedSize int64) string {
	return buildWindowsApplyScriptPS1WithOpts(pkgPath, exePath, isSetup, oldPID, expectedSize, 18890, nil)
}

// buildWindowsApplyScriptPS1WithOpts generates a UTF-8 BOM PowerShell updater with:
//   - Full Chinese/Unicode path support (zero GBK/CP936 mojibake!)
//   - Exact PID wait + loopback health port release wait (never races single-instance check!)
//   - Same-directory atomic staging + byte-size verification + automatic rollback on ANY failure
//   - Single verified relaunch preserving exact runtime CLI flags + "QuantPulse" /api/health body verification!
func buildWindowsApplyScriptPS1WithOpts(pkgPath, exePath string, isSetup bool, oldPID int, expectedSize int64, healthPort int, relaunchArgs []string) string {
	if healthPort <= 0 {
		healthPort = 18890
	}
	argArrayPS := psArgArrayLiteral(relaunchArgs)
	healthURL := fmt.Sprintf("http://127.0.0.1:%d/api/health", healthPort)
	relaunchHelper := fmt.Sprintf(`
$HealthUrl = %s
$LaunchArgs = %s
function Test-QpHealth {
  try {
    $resp = Invoke-WebRequest -Uri $HealthUrl -UseBasicParsing -TimeoutSec 1 -ErrorAction Stop
    if ($resp.StatusCode -eq 200 -and ($resp.Content -match 'QuantPulse')) {
      return $true
    }
  } catch {}
  return $false
}
function Launch-Verified($TargetExe) {
  if (-not (Test-Path -LiteralPath $TargetExe)) {
    Log "ERROR: Target exe missing: $TargetExe"
    return $false
  }
  $WorkDir = Split-Path -Parent $TargetExe
  Unblock-File -LiteralPath $TargetExe -ErrorAction SilentlyContinue
  Start-Sleep -Milliseconds 600

  for ($attempt = 1; $attempt -le 3; $attempt++) {
    Log "Relaunch attempt $attempt -> $TargetExe"
    try {
      Start-Process -FilePath $TargetExe -ArgumentList $LaunchArgs -WorkingDirectory $WorkDir -ErrorAction Stop
    } catch {
      Log "Start-Process attempt $attempt failed: $_"
      try {
        Start-Process -FilePath 'explorer.exe' -ArgumentList ('"' + $TargetExe + '"') -ErrorAction SilentlyContinue
      } catch {}
    }
    for ($w = 0; $w -lt 14; $w++) {
      Start-Sleep -Milliseconds 500
      if (Test-QpHealth) {
        Log "Verified healthy relaunch on $HealthUrl (attempt $attempt)"
        return $true
      }
      $baseName = [System.IO.Path]::GetFileNameWithoutExtension($TargetExe)
      $alive = Get-Process -Name $baseName -ErrorAction SilentlyContinue | Where-Object { $_.Id -ne $OldPid }
      if ($alive -and $w -ge 6) {
        Log "Verified running process $baseName (PID=$($alive[0].Id))"
        return $true
      }
    }
    Start-Sleep -Milliseconds 1200
  }
  Log "Final explorer.exe fallback launch -> $TargetExe"
  Start-Process -FilePath 'explorer.exe' -ArgumentList ('"' + $TargetExe + '"') -ErrorAction SilentlyContinue
  return $false
}
`, psQuote(healthURL), argArrayPS)
	if isSetup {
		return fmt.Sprintf(`$ErrorActionPreference = 'Continue'
$LogFile = Join-Path $env:TEMP 'quantpulse-update.log'
function Log($m) { Add-Content -Path $LogFile -Value ("[" + (Get-Date -Format 'HH:mm:ss') + "] " + $m) -Encoding UTF8 -ErrorAction SilentlyContinue }

$PkgPath = %s
$ExePath = %s
$OldPid = %d
$InstallDir = Split-Path -Parent $ExePath
Log "Starting Setup update: pkg=$PkgPath exe=$ExePath oldPid=$OldPid"
%s

# 1. Wait cleanly for previous QuantPulse.exe PID to exit (never kill installer tree!)
for ($i = 0; $i -lt 30; $i++) {
  $p = Get-Process -Id $OldPid -ErrorAction SilentlyContinue
  if (-not $p) { break }
  if ($i -eq 14) { Stop-Process -Id $OldPid -Force -ErrorAction SilentlyContinue }
  Start-Sleep -Milliseconds 500
}
Start-Sleep -Milliseconds 600

if (-not (Test-Path -LiteralPath $PkgPath)) {
  Log "ERROR: Setup package missing at $PkgPath"
  Launch-Verified $ExePath | Out-Null
  exit 1
}
Unblock-File -LiteralPath $PkgPath -ErrorAction SilentlyContinue

# 2. Persist exact current InstallDir to registry so NSIS installs into the exact same folder (even with Chinese/spaces!)
if ($InstallDir) {
  New-Item -Path 'HKCU:\Software\QuantPulse' -Force -ErrorAction SilentlyContinue | Out-Null
  Set-ItemProperty -Path 'HKCU:\Software\QuantPulse' -Name 'InstallDir' -Value $InstallDir -ErrorAction SilentlyContinue
}

# 3. Run NSIS silent in-place installer and wait for completion (NSIS no longer launches app itself — zero double-launch!)
Log "Launching NSIS installer /S..."
$proc = Start-Process -FilePath $PkgPath -ArgumentList '/S' -PassThru -Wait
Log "NSIS exited with code $($proc.ExitCode)"
Start-Sleep -Milliseconds 800

# 4. Verify installed executable exists and relaunch ONCE cleanly
$LaunchExe = $ExePath
if (-not (Test-Path -LiteralPath $LaunchExe)) {
  $DefaultExe = Join-Path $env:LOCALAPPDATA 'Programs\QuantPulse\QuantPulse.exe'
  if (Test-Path -LiteralPath $DefaultExe) { $LaunchExe = $DefaultExe }
}
if (-not (Test-QpHealth)) {
  Launch-Verified $LaunchExe | Out-Null
} else {
  Log "QuantPulse already relaunched and healthy on $HealthUrl"
}

if ($proc -and $proc.ExitCode -eq 0) {
  Remove-Item -LiteralPath $PkgPath -Force -ErrorAction SilentlyContinue
}
Remove-Item -LiteralPath $MyInvocation.MyCommand.Path -Force -ErrorAction SilentlyContinue
`, psQuote(pkgPath), psQuote(exePath), oldPID, relaunchHelper)
	}

	return fmt.Sprintf(`$ErrorActionPreference = 'Continue'
$LogFile = Join-Path $env:TEMP 'quantpulse-update.log'
function Log($m) { Add-Content -Path $LogFile -Value ("[" + (Get-Date -Format 'HH:mm:ss') + "] " + $m) -Encoding UTF8 -ErrorAction SilentlyContinue }

$PkgPath = %s
$ExePath = %s
$OldPid = %d
$ExpectedSize = %d
$ExeDir = Split-Path -Parent $ExePath
$NewPath = $ExePath + '.new'
$OldPath = $ExePath + '.old'
Log "Starting Portable update: pkg=$PkgPath exe=$ExePath oldPid=$OldPid expectedSize=$ExpectedSize"
%s

# 1. Wait cleanly for old process PID to release the exe lock
for ($i = 0; $i -lt 30; $i++) {
  $p = Get-Process -Id $OldPid -ErrorAction SilentlyContinue
  if (-not $p) { break }
  if ($i -eq 14) { Stop-Process -Id $OldPid -Force -ErrorAction SilentlyContinue }
  Start-Sleep -Milliseconds 500
}
Start-Sleep -Milliseconds 500

# 2. Pre-flight check: verify downloaded package exists and matches size BEFORE touching user's app!
if (-not (Test-Path -LiteralPath $PkgPath)) {
  Log "ABORT: Package missing, keeping original exe"
  Launch-Verified $ExePath | Out-Null
  exit 1
}
$pkgLen = (Get-Item -LiteralPath $PkgPath).Length
if ($ExpectedSize -gt 0 -and $pkgLen -lt $ExpectedSize) {
  Log "ABORT: Package truncated ($pkgLen < $ExpectedSize), keeping original exe"
  Launch-Verified $ExePath | Out-Null
  exit 1
}
Unblock-File -LiteralPath $PkgPath -ErrorAction SilentlyContinue

# 3. Same-directory staging copy (guarantees same-volume atomic rename even across C: -> D: drives!)
Remove-Item -LiteralPath $NewPath -Force -ErrorAction SilentlyContinue
Copy-Item -LiteralPath $PkgPath -Destination $NewPath -Force -ErrorAction SilentlyContinue
if (-not (Test-Path -LiteralPath $NewPath) -or ((Get-Item -LiteralPath $NewPath).Length -ne $pkgLen)) {
  Log "ABORT: Staging copy failed, keeping original exe"
  Remove-Item -LiteralPath $NewPath -Force -ErrorAction SilentlyContinue
  Launch-Verified $ExePath | Out-Null
  exit 1
}
Unblock-File -LiteralPath $NewPath -ErrorAction SilentlyContinue

# 4. Atomic swap with retry & automatic rollback (NEVER delete .old until new exe is verified in place!)
Remove-Item -LiteralPath $OldPath -Force -ErrorAction SilentlyContinue
$movedOld = $false
for ($i = 0; $i -lt 25; $i++) {
  try {
    if (Test-Path -LiteralPath $ExePath) {
      Move-Item -LiteralPath $ExePath -Destination $OldPath -Force -ErrorAction Stop
    }
    $movedOld = $true
    break
  } catch {
    Start-Sleep -Milliseconds 500
  }
}

$swapped = $false
if ($movedOld) {
  try {
    Move-Item -LiteralPath $NewPath -Destination $ExePath -Force -ErrorAction Stop
    if ((Test-Path -LiteralPath $ExePath) -and ((Get-Item -LiteralPath $ExePath).Length -eq $pkgLen)) {
      $swapped = $true
    }
  } catch {
    Log "ERROR moving staged exe into place: $_"
  }
}

if (-not $swapped) {
  Log "ROLLBACK: Restoring original exe from $OldPath"
  if ((Test-Path -LiteralPath $OldPath) -and -not (Test-Path -LiteralPath $ExePath)) {
    Move-Item -LiteralPath $OldPath -Destination $ExePath -Force -ErrorAction SilentlyContinue
  }
  Remove-Item -LiteralPath $NewPath -Force -ErrorAction SilentlyContinue
} else {
  Log "SUCCESS: Verified new exe ($pkgLen B) in place"
  Remove-Item -LiteralPath $OldPath -Force -ErrorAction SilentlyContinue
  Remove-Item -LiteralPath $PkgPath -Force -ErrorAction SilentlyContinue
}

# 5. Verified relaunch with Unblock-File + Defender lock retry + health probe
Launch-Verified $ExePath | Out-Null
Remove-Item -LiteralPath $MyInvocation.MyCommand.Path -Force -ErrorAction SilentlyContinue
`, psQuote(pkgPath), psQuote(exePath), oldPID, expectedSize, relaunchHelper)
}

// buildWindowsApplyScript is the UTF-8 (chcp 65001) cmd.exe fallback with rollback protection and ping -n delay.
func buildWindowsApplyScript(pkgPath, exePath string, isSetup bool) string {
	return buildWindowsApplyScriptWithOpts(pkgPath, exePath, isSetup, nil)
}

func buildWindowsApplyScriptWithOpts(pkgPath, exePath string, isSetup bool, relaunchArgs []string) string {
	args := make([]string, 0, len(relaunchArgs)+1)
	args = append(args, "--elevated-handoff")
	for _, a := range relaunchArgs {
		if a != "" && a != "--elevated-handoff" {
			args = append(args, a)
		}
	}
	argStr := syspriv.JoinWindowsArgs(args)
	if isSetup {
		return fmt.Sprintf(
			"@echo off\r\n"+
				"chcp 65001 >nul\r\n"+
				"ping -n 3 127.0.0.1 >nul\r\n"+
				"\"%s\" /S\r\n"+
				"if errorlevel 1 goto :relaunch\r\n"+
				"del /f /q \"%s\" 2>nul\r\n"+
				":relaunch\r\n"+
				"if exist \"%s\" start \"\" \"%s\" %s\r\n"+
				"del /f /q \"%%~f0\" 2>nul\r\n",
			pkgPath, pkgPath, exePath, exePath, argStr,
		)
	}
	return fmt.Sprintf(
		"@echo off\r\n"+
			"chcp 65001 >nul\r\n"+
			"if not exist \"%s\" goto :relaunch\r\n"+
			"copy /Y \"%s\" \"%s.new\" >nul 2>nul\r\n"+
			"if not exist \"%s.new\" goto :relaunch\r\n"+
			"for /L %%%%i in (1,1,25) do (\r\n"+
			"  ping -n 2 127.0.0.1 >nul\r\n"+
			"  move /Y \"%s\" \"%s.old\" >nul 2>nul && goto :swapped\r\n"+
			")\r\n"+
			":swapped\r\n"+
			"move /Y \"%s.new\" \"%s\" >nul 2>nul\r\n"+
			"if not exist \"%s\" (\r\n"+
			"  if exist \"%s.old\" move /Y \"%s.old\" \"%s\" >nul 2>nul\r\n"+
			"  goto :relaunch\r\n"+
			")\r\n"+
			"del /f /q \"%s\" 2>nul\r\n"+
			"del /f /q \"%s.old\" 2>nul\r\n"+
			":relaunch\r\n"+
			"if exist \"%s\" start \"\" \"%s\" %s\r\n"+
			"del /f /q \"%%~f0\" 2>nul\r\n",
		pkgPath, pkgPath, exePath, exePath,
		exePath, exePath,
		exePath, exePath,
		exePath, exePath, exePath, exePath,
		pkgPath, exePath,
		exePath, exePath, argStr,
	)
}

func buildMacApplyScript(pkgPath, targetApp string, oldPID int) string {
	return buildMacApplyScriptWithOpts(pkgPath, targetApp, oldPID, 18890, nil)
}

func buildMacApplyScriptWithOpts(pkgPath, targetApp string, oldPID, healthPort int, relaunchArgs []string) string {
	if healthPort <= 0 {
		healthPort = 18890
	}
	bashArgs := make([]string, 0, len(relaunchArgs)+1)
	bashArgs = append(bashArgs, "--elevated-handoff")
	for _, a := range relaunchArgs {
		if a != "" && a != "--elevated-handoff" {
			bashArgs = append(bashArgs, a)
		}
	}
	var quotedBashArgs []string
	for _, a := range bashArgs {
		quotedBashArgs = append(quotedBashArgs, fmt.Sprintf("%q", a))
	}
	argsDecl := strings.Join(quotedBashArgs, " ")
	healthURL := fmt.Sprintf("http://127.0.0.1:%d/api/health", healthPort)

	return fmt.Sprintf(`#!/bin/bash
set -uo pipefail
LOG="/tmp/quantpulse-update.log"
exec >>"$LOG" 2>&1
echo "[$(date '+%%H:%%M:%%S')] Starting macOS atomic update"

PKG=%q
TARGET=%q
OLD_PID=%d
HEALTH_URL=%q
LAUNCH_ARGS=(%s)
STAGE="$(mktemp -d /tmp/quantpulse-stage.XXXXXX)"
cleanup() { rm -rf "$STAGE" "$0"; }
trap cleanup EXIT

relaunch_mac() {
  local app="$1"
  [ -d "$app" ] || return 1
  xattr -cr "$app" 2>/dev/null || true
  xattr -rd com.apple.quarantine "$app" 2>/dev/null || true
  /System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister -f "$app" >/dev/null 2>&1 || true
  sleep 0.4
  echo "[$(date '+%%H:%%M:%%S')] Relaunching $app (open -n)"
  open -n "$app" --args "${LAUNCH_ARGS[@]}" >/dev/null 2>&1 || true
  for _ in $(seq 1 12); do
    sleep 0.5
    if curl -fsS --max-time 1 "$HEALTH_URL" 2>/dev/null | grep -q "QuantPulse"; then
      echo "[$(date '+%%H:%%M:%%S')] Verified healthy relaunch on $HEALTH_URL"
      return 0
    fi
  done
  echo "[$(date '+%%H:%%M:%%S')] open -n did not bring up server; launching binary directly as fallback"
  nohup "$app/Contents/MacOS/QuantPulse" "${LAUNCH_ARGS[@]}" >/dev/null 2>&1 </dev/null &
}

# 1. Wait cleanly for previous QuantPulse PID to exit
for _ in $(seq 1 35); do
  if ! kill -0 "$OLD_PID" 2>/dev/null; then break; fi
  sleep 0.25
done
sleep 0.4

# 2. Ensure target parent directory is writable (fallback to ~/Applications if /Applications is root-locked)
PARENT_DIR="$(dirname "$TARGET")"
if [ ! -w "$PARENT_DIR" ]; then
  mkdir -p "$HOME/Applications"
  TARGET="$HOME/Applications/QuantPulse.app"
fi

# 3. Extract and validate new app bundle BEFORE touching existing $TARGET
if [ ! -f "$PKG" ]; then
  echo "ERROR: package missing: $PKG"
  relaunch_mac "$TARGET"
  exit 1
fi
xattr -cr "$PKG" 2>/dev/null || true
ditto -x -k "$PKG" "$STAGE"
NEW_APP="$(find "$STAGE" -maxdepth 2 -name 'QuantPulse.app' -type d | head -n 1)"
if [ -z "$NEW_APP" ] || [ ! -f "$NEW_APP/Contents/MacOS/QuantPulse" ]; then
  echo "ERROR: extracted QuantPulse.app invalid"
  relaunch_mac "$TARGET"
  exit 1
fi

rm -rf "${TARGET}.new" "${TARGET}.old"
if ! ditto "$NEW_APP" "${TARGET}.new"; then
  echo "ERROR: ditto to ${TARGET}.new failed"
  rm -rf "${TARGET}.new"
  relaunch_mac "$TARGET"
  exit 1
fi
chmod +x "${TARGET}.new/Contents/MacOS/QuantPulse" || true
xattr -cr "${TARGET}.new" 2>/dev/null || true
xattr -rd com.apple.quarantine "${TARGET}.new" 2>/dev/null || true
codesign --force --deep --sign - "${TARGET}.new" >/dev/null 2>&1 || true

if [ ! -x "${TARGET}.new/Contents/MacOS/QuantPulse" ]; then
  echo "ERROR: staged binary not executable"
  rm -rf "${TARGET}.new"
  relaunch_mac "$TARGET"
  exit 1
fi

# 4. Atomic swap with guaranteed rollback (NEVER leave $TARGET missing!)
if [ -d "$TARGET" ]; then
  if ! mv "$TARGET" "${TARGET}.old"; then
    echo "ERROR: failed to move old bundle"
    rm -rf "${TARGET}.new"
    relaunch_mac "$TARGET"
    exit 1
  fi
fi

if ! mv "${TARGET}.new" "$TARGET" || [ ! -x "$TARGET/Contents/MacOS/QuantPulse" ]; then
  echo "ERROR: swap failed, rolling back ${TARGET}.old -> $TARGET"
  rm -rf "$TARGET" "${TARGET}.new"
  [ -d "${TARGET}.old" ] && mv "${TARGET}.old" "$TARGET" || true
  relaunch_mac "$TARGET"
  exit 1
fi

# 5. Verified in place -> remove old backup & zip, re-register LaunchServices, and relaunch with health check!
rm -rf "${TARGET}.old" "$PKG"
relaunch_mac "$TARGET"
`, pkgPath, targetApp, oldPID, healthURL, argsDecl)
}

func extractLinuxTarGzBinary(tarGzPath, outPath string) error {
	f, err := os.Open(tarGzPath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeReg && filepath.Base(hdr.Name) == "quantpulse" {
			out, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
			if err != nil {
				return err
			}
			_, cerr := io.Copy(out, tr)
			_ = out.Close()
			return cerr
		}
	}
	return errors.New("压缩包中未找到 quantpulse 可执行文件")
}
