package broker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"quantpulse/internal/market"
	"quantpulse/internal/store"
	"quantpulse/internal/syspriv"
	"quantpulse/internal/types"
)

// LocalEnvScanResult reports trading software, bridges, OS admin privilege state, and proxy ports discovered on the user's machine.
type LocalEnvScanResult struct {
	OS                 string   `json:"os"`
	IsAdmin            bool     `json:"isAdmin"`
	NeedsElevation     bool     `json:"needsElevation,omitempty"`
	ElevatedTarget     string   `json:"elevatedTarget,omitempty"`
	ElevationReason    string   `json:"elevationReason,omitempty"`
	QMTDirs            []string `json:"qmtDirs"`
	QMTPython          string   `json:"qmtPython,omitempty"`
	XiadanPaths        []string `json:"xiadanPaths"`
	TDXPaths           []string `json:"tdxPaths"`
	NativeWin32Window  string   `json:"nativeWin32Window,omitempty"`
	DetectedBrokerName string   `json:"detectedBrokerName,omitempty"`
	RunningBrokers     []string `json:"runningBrokers,omitempty"`
	MT4ExpertsDirs     []string `json:"mt4ExpertsDirs"`
	MT5ExpertsDirs     []string `json:"mt5ExpertsDirs"`
	MT4StateReady      bool     `json:"mt4StateReady"`
	MT5StateReady      bool     `json:"mt5StateReady"`
	MT4CommonDir       string   `json:"mt4CommonDir,omitempty"`
	MT5CommonDir       string   `json:"mt5CommonDir,omitempty"`
	SystemPython       string   `json:"systemPython,omitempty"`
	DetectedProxy      string   `json:"detectedProxy,omitempty"`
	Summary            string   `json:"summary"`
}

// LiveSyncHoldingInput seeds an existing real-account stock/crypto/FX position when enabling zero-plugin live_sync mode.
type LiveSyncHoldingInput struct {
	Symbol   string  `json:"symbol"`
	Quantity float64 `json:"quantity"`
	AvgCost  float64 `json:"avgCost"`
}

// OneClickConnectRequest drives the unified 30-second zero-friction real-account wizard for all 4 markets.
type OneClickConnectRequest struct {
	BrokerID              string                 `json:"brokerId"`               // ths | tencent | mt5 | mt4 | binance | okx | bybit | alpaca
	BrokerBrand           string                 `json:"brokerBrand,omitempty"`  // e.g. "guotou" / "国投证券（原安信证券）"
	ConnectStyle          string                 `json:"connectStyle,omitempty"` // auto_pc | qmt | native_win32 | ths_tdx | direct_api | live_sync | native_mt | api_auto
	Mode                  string                 `json:"mode,omitempty"`         // optional live | testnet | paper | bridge | native_win32 | live_sync
	Endpoint              string                 `json:"endpoint,omitempty"`     // direct local/remote QMT/PTrade/broker HTTP gateway URL
	AccountID             string                 `json:"accountId,omitempty"`
	SilentReconnect       bool                   `json:"-"`
	ClientPath            string                 `json:"clientPath,omitempty"`
	CommonDir             string                 `json:"commonDir,omitempty"`
	ProxyURL              string                 `json:"proxyUrl,omitempty"`
	APIKey                string                 `json:"apiKey,omitempty"`
	APISecret             string                 `json:"apiSecret,omitempty"`
	Passphrase            string                 `json:"passphrase,omitempty"`
	InitialCash           float64                `json:"initialCash,omitempty"`
	Holdings              []LiveSyncHoldingInput `json:"holdings,omitempty"`
	WebhookURL            string                 `json:"webhookUrl,omitempty"`
	AllowLiveSyncFallback bool                   `json:"allowLiveSyncFallback,omitempty"`
	AutoStartAutopilot    *bool                  `json:"autoStartAutopilot,omitempty"` // Default true: immediately launch zero-effort full autopilot after connecting!
}

// OneClickConnectResponse returns the immediate connection result, live account snapshot, privilege diagnostics, and auto-autopilot status.
type OneClickConnectResponse struct {
	OK               bool                   `json:"ok"`
	Connected        bool                   `json:"connected"`
	ModeUsed         string                 `json:"modeUsed"`
	BrokerLabel      string                 `json:"brokerLabel,omitempty"`
	ProxyDetected    string                 `json:"proxyDetected,omitempty"`
	IsAdmin          bool                   `json:"isAdmin,omitempty"`
	NeedsElevation   bool                   `json:"needsElevation,omitempty"`
	ElevatedTarget   string                 `json:"elevatedTarget,omitempty"`
	ElevationReason  string                 `json:"elevationReason,omitempty"`
	AutopilotStarted bool                   `json:"autopilotStarted,omitempty"`
	AutopilotMessage string                 `json:"autopilotMessage,omitempty"`
	AutopilotBots    []types.BotInstance    `json:"autopilotBots,omitempty"`
	Message          string                 `json:"message"`
	NextSteps        []string               `json:"nextSteps,omitempty"`
	DeployedFiles    []string               `json:"deployedFiles,omitempty"`
	Scan             *LocalEnvScanResult    `json:"scan,omitempty"`
	Broker           types.BrokerProfile    `json:"broker"`
	Brokers          []types.BrokerProfile  `json:"brokers"`
	Account          *types.AccountSnapshot `json:"account,omitempty"`
	Positions        []types.Position       `json:"positions,omitempty"`
}

// CleanSecretInput strips surrounding whitespace, quotes, and accidental copied labels (e.g. "API Key: xxx").
func CleanSecretInput(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	for _, prefix := range []string{"API Key:", "Api Key:", "api key:", "API_KEY=", "Secret Key:", "Secret:", "API Secret:", "Passphrase:"} {
		if strings.HasPrefix(s, prefix) {
			s = strings.TrimSpace(strings.TrimPrefix(s, prefix))
		}
	}
	s = strings.Trim(s, `"'`+"`")
	// Remove accidental embedded newlines/spaces inside single-token keys
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "")
	return strings.TrimSpace(s)
}

// AutoDetectLocalProxy probes environment proxy settings and common local Clash/v2rayN/Surge HTTP proxy ports.
func AutoDetectLocalProxy(ctx context.Context, targetURL string) string {
	for _, envKey := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		if val := strings.TrimSpace(os.Getenv(envKey)); val != "" {
			if testProxyReachable(ctx, val, targetURL) {
				return val
			}
		}
	}

	ports := []int{7890, 7897, 10809, 10808, 6152, 1080, 8888, 20171}
	type res struct {
		proxy string
		ok    bool
	}
	ch := make(chan res, len(ports))
	for _, port := range ports {
		go func(p int) {
			addr := fmt.Sprintf("127.0.0.1:%d", p)
			conn, err := net.DialTimeout("tcp", addr, 250*time.Millisecond)
			if err != nil {
				ch <- res{}
				return
			}
			_ = conn.Close()
			proxyStr := "http://" + addr
			if targetURL == "" || testProxyReachable(ctx, proxyStr, targetURL) {
				ch <- res{proxy: proxyStr, ok: true}
				return
			}
			ch <- res{}
		}(port)
	}
	for range ports {
		r := <-ch
		if r.ok && r.proxy != "" {
			return r.proxy
		}
	}
	return ""
}

func testProxyReachable(ctx context.Context, proxyStr, targetURL string) bool {
	pu, err := url.Parse(proxyStr)
	if err != nil {
		return false
	}
	tr := &http.Transport{Proxy: http.ProxyURL(pu)}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 1800 * time.Millisecond}
	probeURL := targetURL
	if probeURL == "" {
		probeURL = "https://api.ipify.org"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode > 0
}

// DetectPublicExitIP returns the user's current public outbound IP (respecting proxyURL or auto-detected proxy)
// so Binance/OKX users can 1-click copy their exact exit IP for API whitelisting.
func DetectPublicExitIP(ctx context.Context, proxyURL string) (string, string, error) {
	usedProxy := strings.TrimSpace(proxyURL)
	if usedProxy == "" {
		usedProxy = AutoDetectLocalProxy(ctx, "https://api.ipify.org")
	}
	tr := &http.Transport{}
	if usedProxy != "" {
		if pu, err := url.Parse(usedProxy); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 4 * time.Second}

	for _, endpoint := range []string{"https://api.ipify.org", "https://ifconfig.me/ip", "https://icanhazip.com"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 128))
		_ = resp.Body.Close()
		if rerr == nil && resp.StatusCode == 200 {
			ip := strings.TrimSpace(string(raw))
			if net.ParseIP(ip) != nil {
				return ip, usedProxy, nil
			}
		}
	}
	return "", usedProxy, fmt.Errorf("无法获取本机公网出口 IP，请检查网络连接或开启代理后重试")
}

// ScanLocalTradingEnv inspects the host OS in <1s for QMT, PTrade, xiadan.exe, all 22+ broker PC clients,
// MT4/MT5 terminals, OS Admin elevation mismatches, Python, and local proxy.
func ScanLocalTradingEnv(ctx context.Context, brokerHint string) LocalEnvScanResult {
	isAdmin := syspriv.IsCurrentProcessAdmin()
	res := LocalEnvScanResult{
		OS:             runtime.GOOS,
		IsAdmin:        isAdmin,
		QMTDirs:        []string{},
		XiadanPaths:    []string{},
		TDXPaths:       []string{},
		MT4ExpertsDirs: DetectMTExpertsDirs("mt4"),
		MT5ExpertsDirs: DetectMTExpertsDirs("mt5"),
	}

	if dir, ready := FindActiveMTCommonDir("mt4", ""); dir != "" {
		res.MT4CommonDir = dir
		res.MT4StateReady = ready
	}
	if dir, ready := FindActiveMTCommonDir("mt5", ""); dir != "" {
		res.MT5CommonDir = dir
		res.MT5StateReady = ready
	}

	// Scan Windows running broker processes + drives for QMT, PTrade, xiadan.exe, and all 22+ broker PC clients
	if runtime.GOOS == "windows" {
		preset := ResolveCNBroker(brokerHint)
		drives := []string{"C:", "D:", "E:", "F:", "G:"}
		seenQMT := map[string]bool{}
		seenXD := map[string]bool{}
		seenTDX := map[string]bool{}
		seenRunning := map[string]bool{}
		recordRunningExe := func(exePath string) {
			exePath = strings.TrimSpace(exePath)
			if exePath == "" {
				return
			}
			base := strings.ToLower(filepath.Base(exePath))
			if !seenRunning[strings.ToLower(exePath)] {
				seenRunning[strings.ToLower(exePath)] = true
				res.RunningBrokers = append(res.RunningBrokers, filepath.Base(exePath))
			}
			dir := filepath.Dir(exePath)
			if strings.Contains(base, "xtminiqmt") || strings.Contains(base, "xtitclient") || strings.Contains(base, "xtquant") {
				for _, cand := range []string{
					filepath.Join(dir, "userdata_mini"),
					filepath.Join(filepath.Dir(dir), "userdata_mini"),
					filepath.Join(filepath.Dir(filepath.Dir(dir)), "userdata_mini"),
				} {
					if st, serr := os.Stat(cand); serr == nil && st.IsDir() && !seenQMT[cand] {
						seenQMT[cand] = true
						res.QMTDirs = append(res.QMTDirs, cand)
						if res.QMTPython == "" {
							for _, pyCand := range []string{
								filepath.Join(filepath.Dir(cand), "bin.x64", "python.exe"),
								filepath.Join(dir, "python.exe"),
							} {
								if _, pyErr := os.Stat(pyCand); pyErr == nil {
									res.QMTPython = pyCand
									break
								}
							}
						}
					}
				}
			} else if strings.Contains(base, "xiadan") && strings.HasSuffix(base, ".exe") && !seenXD[exePath] {
				seenXD[exePath] = true
				res.XiadanPaths = append(res.XiadanPaths, exePath)
			} else if IsLikelyBrokerExePath(exePath) && !seenTDX[exePath] {
				seenTDX[exePath] = true
				res.TDXPaths = append(res.TDXPaths, exePath)
			}
		}

		// 1. Fast <5ms crash-safe Win32 window scan catches running 国投交易/富易/东财/华泰/中信/海王星/易淘金/QMT/PTrade/xiadan windows!
		if winInfo := DetectNativeWin32BrokerFor(brokerHint); winInfo.Found {
			res.NativeWin32Window = winInfo.WindowTitle
			if winInfo.ExePath != "" {
				recordRunningExe(winInfo.ExePath)
			}
			if detected, ok := DetectCNBrokerFromHint(winInfo.WindowTitle, winInfo.ExePath); ok {
				res.DetectedBrokerName = detected.Name
			} else if winInfo.WindowTitle != "" {
				res.DetectedBrokerName = winInfo.WindowTitle
			} else if winInfo.ClientKind == "ths_xiadan" {
				res.DetectedBrokerName = "同花顺通用实盘"
			}
			if winInfo.Elevated && !isAdmin {
				target := winInfo.WindowTitle
				if target == "" {
					target = res.DetectedBrokerName
				}
				if target == "" {
					target = winInfo.ProcessName
				}
				res.NeedsElevation = true
				res.ElevatedTarget = target
				res.ElevationReason = fmt.Sprintf("检测到您正在运行的【%s】处于 Windows 管理员权限，而 QuantPulse 当前为普通权限；请点击「申请管理员权限」授权重启后 2 秒自动接管并全自动托管！", target)
			}
		}

		recordCandidateExe := func(exePath string) {
			exePath = strings.TrimSpace(exePath)
			if exePath == "" {
				return
			}
			recordRunningExe(exePath)
			dir := filepath.Dir(exePath)
			for _, sib := range []string{
				filepath.Join(dir, "xiadan.exe"),
				filepath.Join(dir, "Tc.exe"),
				filepath.Join(dir, "TdxW.exe"),
				filepath.Join(dir, "emtrade.exe"),
				filepath.Join(dir, "mainfree.exe"),
				filepath.Join(dir, "PTrade.exe"),
				filepath.Join(filepath.Dir(dir), "xiadan.exe"),
				filepath.Join(filepath.Dir(dir), "Tc.exe"),
			} {
				if st, serr := os.Stat(sib); serr == nil && !st.IsDir() {
					recordRunningExe(sib)
				}
			}
			for _, qcand := range []string{
				filepath.Join(dir, "userdata_mini"),
				filepath.Join(filepath.Dir(dir), "userdata_mini"),
			} {
				if st, serr := os.Stat(qcand); serr == nil && st.IsDir() && !seenQMT[qcand] {
					seenQMT[qcand] = true
					res.QMTDirs = append(res.QMTDirs, qcand)
				}
			}
		}

		// 2. Native <5ms Toolhelp32 running process scan (100% UTF-8, zero PowerShell — catches tray-minimized & elevated brokers too!)
		for _, proc := range ScanWindowsRunningBrokerDetails() {
			recordCandidateExe(proc.ExePath)
			if res.DetectedBrokerName == "" {
				if detected, ok := DetectCNBrokerFromHint(proc.ExePath); ok {
					res.DetectedBrokerName = detected.Name
				}
			}
			if proc.Elevated && !isAdmin && !res.NeedsElevation {
				target := filepath.Base(proc.ExePath)
				if detected, ok := DetectCNBrokerFromHint(proc.ExePath); ok {
					target = detected.ShortName + "（" + target + "）"
				}
				res.NeedsElevation = true
				res.ElevatedTarget = target
				res.ElevationReason = fmt.Sprintf("检测到本机运行的券商客户端【%s】正以管理员身份运行，请点击「申请管理员权限」授权重启 QuantPulse，即可自动读写持仓并全自动下单！", target)
			}
		}

		// 3. Native <15ms Windows Registry Uninstall scanner (HKLM/WOW6432Node/HKCU — 100% UTF-8, finds ALL 22+ brokers anywhere!)
		for _, inst := range ScanWindowsInstalledBrokers() {
			if inst.ExePath != "" {
				recordCandidateExe(inst.ExePath)
			}
			if res.DetectedBrokerName == "" {
				if detected, ok := DetectCNBrokerFromHint(inst.DisplayName, inst.ExePath, inst.InstallDir); ok {
					res.DetectedBrokerName = detected.Name
				}
			}
		}

		// 4. UTF-8 Desktop + All-Users Start Menu (ProgramData) shortcut scanner fallback when needed
		if len(res.QMTDirs) == 0 && len(res.XiadanPaths) == 0 && len(res.TDXPaths) == 0 {
			for _, lnkTarget := range ScanWindowsShortcutsUTF8(ctx) {
				recordCandidateExe(lnkTarget)
				if res.DetectedBrokerName == "" {
					if detected, ok := DetectCNBrokerFromHint(lnkTarget); ok {
						res.DetectedBrokerName = detected.Name
					}
				}
			}
		}

		// 5. Also check user profile, AppData, and C:\..G:\ roots (both Chinese and ASCII/Pinyin broker folder names!)
		extraRoots := []string{}
		if home, herr := os.UserHomeDir(); herr == nil && home != "" {
			extraRoots = append(extraRoots, home, filepath.Join(home, "Desktop"))
		}
		if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
			extraRoots = append(extraRoots, localApp)
		}
		for _, eroot := range extraRoots {
			for _, pat := range []string{
				filepath.Join(eroot, "*", "userdata_mini"),
				filepath.Join(eroot, "*", "*", "userdata_mini"),
			} {
				if hits, err := filepath.Glob(pat); err == nil {
					for _, h := range hits {
						if !seenQMT[h] {
							seenQMT[h] = true
							res.QMTDirs = append(res.QMTDirs, h)
							if res.QMTPython == "" {
								pyCand := filepath.Join(filepath.Dir(h), "bin.x64", "python.exe")
								if _, perr := os.Stat(pyCand); perr == nil {
									res.QMTPython = pyCand
								}
							}
						}
					}
				}
			}
		}

		for _, drv := range drives {
			root := drv + `\`
			if _, err := os.Stat(root); err != nil {
				continue
			}
			for _, pat := range []string{
				filepath.Join(root, "*", "userdata_mini"),
				filepath.Join(root, "*", "*", "userdata_mini"),
				filepath.Join(root, "Program Files*", "*", "userdata_mini"),
				filepath.Join(root, "Program Files*", "*", "*", "userdata_mini"),
			} {
				if hits, err := filepath.Glob(pat); err == nil {
					for _, h := range hits {
						if !seenQMT[h] {
							seenQMT[h] = true
							res.QMTDirs = append(res.QMTDirs, h)
							if res.QMTPython == "" {
								pyCand := filepath.Join(filepath.Dir(h), "bin.x64", "python.exe")
								if _, perr := os.Stat(pyCand); perr == nil {
									res.QMTPython = pyCand
								}
							}
						}
					}
				}
			}
			for _, pat := range []string{
				filepath.Join(root, "*", "xiadan.exe"),
				filepath.Join(root, "*", "*", "xiadan.exe"),
				filepath.Join(root, "Program Files*", "*", "xiadan.exe"),
				filepath.Join(root, "Program Files*", "*", "*", "xiadan.exe"),
			} {
				if hits, err := filepath.Glob(pat); err == nil {
					for _, h := range hits {
						if !seenXD[h] {
							seenXD[h] = true
							res.XiadanPaths = append(res.XiadanPaths, h)
						}
					}
				}
			}
			// Direct scan for well-known modern broker executables across drive roots
			for _, knownExe := range []string{"mainfree.exe", "emtrade.exe", "hexin.exe", "PTrade.exe"} {
				for _, pat := range []string{
					filepath.Join(root, "*", knownExe),
					filepath.Join(root, "*", "*", knownExe),
					filepath.Join(root, "Program Files*", "*", knownExe),
				} {
					if hits, err := filepath.Glob(pat); err == nil {
						for _, h := range hits {
							if !seenTDX[h] {
								seenTDX[h] = true
								res.TDXPaths = append(res.TDXPaths, h)
							}
						}
					}
				}
			}
			tdxKeywords := append([]string{
				"国投", "安翼", "安睿", "安信", "axzq", "gtzq", "gtjy", "sdic", "essence", "anyi",
				"国泰", "富易", "锐智", "通财", "gtht", "gtja", "htsec",
				"东财", "东方财富", "eastmoney", "dfcf", "emdesk",
				"华泰", "涨乐", "htsc", "htzq", "zd_htzq",
				"中信", "至信", "至胜", "citics", "ecitic", "zxzq", "zd_zxzq",
				"招商", "智远", "cmschina", "zszq",
				"广发", "易淘金", "操盘手", "gfzq",
				"银河", "海王星", "双子星", "yhzq", "chinastock",
				"平安", "智投", "慧赢", "pazq", "pingan",
				"国信", "金太阳", "guosen", "gxzq",
				"国金", "佣金宝", "gjzq",
				"建投", "csc108", "zxjt",
				"方正", "小方", "foundersc", "fzzq",
				"长江", "金长江", "cjsc", "95579",
				"申万", "宏源", "大赢家", "swhy",
				"光大", "金阳光", "ebscn", "gdzq",
				"兴业", "知己理财", "优理宝", "xyzq",
				"中泰", "齐富通", "zts",
				"东吴", "秀财", "dwzq",
				"中金", "cicc", "ciccwm",
				"tdx",
			}, preset.TDXKeywords...)
			seenKW := map[string]bool{}
			for _, kw := range tdxKeywords {
				kw = strings.TrimSpace(kw)
				lkw := strings.ToLower(kw)
				if lkw == "" || seenKW[lkw] {
					continue
				}
				seenKW[lkw] = true
				for _, exe := range []string{"Tc.exe", "TdxW.exe"} {
					for _, pat := range []string{
						filepath.Join(root, "*"+kw+"*", exe),
						filepath.Join(root, "*", "*"+kw+"*", exe),
						filepath.Join(root, "Program Files*", "*"+kw+"*", exe),
					} {
						if hits, err := filepath.Glob(pat); err == nil {
							for _, h := range hits {
								if !seenTDX[h] {
									seenTDX[h] = true
									res.TDXPaths = append(res.TDXPaths, h)
								}
							}
						}
					}
				}
			}
		}
	}

	// Detect Python 3 on PATH
	for _, bin := range []string{"python3", "python", "py"} {
		if p, err := exec.LookPath(bin); err == nil {
			res.SystemPython = p
			break
		}
	}

	// Fast probe for local proxy port (without slow remote HTTP hop if just scanning)
	pctx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	res.DetectedProxy = AutoDetectLocalProxy(pctx, "")
	cancel()

	var parts []string
	if res.NeedsElevation {
		parts = append(parts, fmt.Sprintf("⚠️ 检测到【%s】以管理员运行（需申请管理员权限）", res.ElevatedTarget))
	}
	if len(res.QMTDirs) > 0 {
		parts = append(parts, fmt.Sprintf("发现 %d 个券商官方 miniQMT 量化接口", len(res.QMTDirs)))
	}
	if res.NativeWin32Window != "" {
		parts = append(parts, fmt.Sprintf("发现运行中的券商交易端【%s】", res.NativeWin32Window))
	} else if len(res.XiadanPaths) > 0 {
		parts = append(parts, fmt.Sprintf("发现 %d 个同花顺下单端", len(res.XiadanPaths)))
	}
	if len(res.TDXPaths) > 0 {
		parts = append(parts, fmt.Sprintf("发现 %d 个已安装的券商桌面客户端", len(res.TDXPaths)))
	}
	if res.MT5StateReady || len(res.MT5ExpertsDirs) > 0 {
		parts = append(parts, "检测到 MT5 终端")
	}
	if res.MT4StateReady || len(res.MT4ExpertsDirs) > 0 {
		parts = append(parts, "检测到 MT4 终端")
	}
	if res.DetectedProxy != "" {
		parts = append(parts, "发现本地代理 "+res.DetectedProxy)
	}
	if len(parts) == 0 {
		if runtime.GOOS == "windows" {
			res.Summary = "暂未扫描到正在运行的券商量化接口或下单端；请打开并登录您的券商桌面客户端（支持国投/富易/东财/华泰/中信/银河/广发/招商/同花顺/miniQMT/PTrade），或填远程券商网关地址直接连通"
		} else {
			res.Summary = fmt.Sprintf("当前为 %s 系统（国内 A 股券商官方 QMT/同花顺仅提供 Windows 端）；可直接填入 Windows/云电脑上的券商网关地址远程全自动买卖 A 股，或直接对接美股/黄金外汇/炒币官方接口", runtime.GOOS)
		}
	} else {
		res.Summary = "本机环境扫描完成：" + strings.Join(parts, " · ")
	}
	return res
}

// BridgeSupervisor manages silent background Python bridge workers launched by 1-click connect.
type BridgeSupervisor struct {
	mu       sync.Mutex
	dataDir  string
	embedded map[string]string // filename -> content
	procs    map[string]*exec.Cmd
}

func NewBridgeSupervisor(dataDir string) *BridgeSupervisor {
	return &BridgeSupervisor{
		dataDir:  dataDir,
		embedded: make(map[string]string),
		procs:    make(map[string]*exec.Cmd),
	}
}

func (s *BridgeSupervisor) SetEmbedded(files map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range files {
		s.embedded[k] = v
	}
}

func (s *BridgeSupervisor) GetEmbedded(filename string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.embedded[filename]
}

func (s *BridgeSupervisor) extractScript(filename string) (string, error) {
	s.mu.Lock()
	content := s.embedded[filename]
	s.mu.Unlock()
	if content == "" {
		return "", fmt.Errorf("未找到内置桥接脚本 %s", filename)
	}
	dir := filepath.Join(s.dataDir, "bridges")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dst := filepath.Join(dir, filename)
	if err := os.WriteFile(dst, []byte(content), 0o755); err != nil {
		return "", err
	}
	return dst, nil
}

func (s *BridgeSupervisor) StartManaged(key, pythonBin, scriptFilename string, args []string) error {
	scriptPath, err := s.extractScript(scriptFilename)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if old, ok := s.procs[key]; ok && old != nil && old.Process != nil {
		_ = old.Process.Kill()
	}
	fullArgs := append([]string{scriptPath}, args...)
	cmd := exec.Command(pythonBin, fullArgs...)
	configureBackgroundCmd(cmd)
	logDir := filepath.Join(s.dataDir, "bridges")
	_ = os.MkdirAll(logDir, 0o755)
	var lf *os.File
	if f, lerr := os.OpenFile(filepath.Join(logDir, key+".log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644); lerr == nil {
		lf = f
		cmd.Stdout = lf
		cmd.Stderr = lf
	}
	if err := cmd.Start(); err != nil {
		if lf != nil {
			_ = lf.Close()
		}
		s.mu.Unlock()
		return err
	}
	// Parent process closes its copy of lf once child inherited stdout/stderr FD
	if lf != nil {
		_ = lf.Close()
	}
	s.procs[key] = cmd
	s.mu.Unlock()
	go func(c *exec.Cmd) { _ = c.Wait() }(cmd)
	return nil
}

func (s *BridgeSupervisor) StopAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, cmd := range s.procs {
		if cmd != nil && cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		delete(s.procs, k)
	}
}

// DispatchWebhookAlert sends a non-blocking JSON trade notification (compatible with 企业微信/钉钉/飞书/Bark/Generic Webhook).
func DispatchWebhookAlert(webhookURL, brokerLabel string, ord types.Order) {
	u := strings.TrimSpace(webhookURL)
	if u == "" || (!strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://")) {
		return
	}
	go func() {
		sideCN := "买入"
		if ord.Side == types.SideSell {
			sideCN = "卖出"
		}
		text := fmt.Sprintf("[QuantPulse 脉动量化 · %s] %s %s %.2f @ %.4f (%s)", brokerLabel, sideCN, ord.Symbol, ord.Quantity, ord.AvgFillPrice, ord.Reason)
		payload := map[string]any{
			"msgtype":  "text",
			"msg_type": "text",
			"title":    "QuantPulse 实盘信号提醒",
			"body":     text,
			"text":     map[string]string{"content": text},
			"content":  map[string]string{"text": text},
			"order":    ord,
		}
		raw, _ := json.Marshal(payload)
		client := &http.Client{Timeout: 4 * time.Second}
		resp, err := client.Post(u, "application/json", bytes.NewReader(raw))
		if err == nil && resp != nil {
			_ = resp.Body.Close()
		}
	}()
}

// OneClickConnect implements zero-friction real-account onboarding across all 4 markets:
//   - A-shares (ths/tencent): Guotou/Anxin & 100+ Chinese brokers via silent auto-scanned PC bridge OR 3-second zero-plugin live_sync
//   - Forex/Gold (mt5/mt4): 1-click EA auto-deployment + native zero-Python Common/Files IPC (or HTTP bridge / live_sync)
//   - Crypto/US (binance/okx/alpaca): smart key cleaner + automatic local proxy discovery + live/testnet auto-matching
func (r *Registry) OneClickConnect(ctx context.Context, req OneClickConnectRequest) (OneClickConnectResponse, error) {
	id := strings.ToLower(strings.TrimSpace(req.BrokerID))
	if id == "" {
		id = "ths"
	}
	ad, err := r.Get(id)
	if err != nil {
		return OneClickConnectResponse{}, err
	}

	var resp OneClickConnectResponse
	switch id {
	case "ths", "tencent":
		resp, err = r.oneClickConnectCN(ctx, id, ad, req)
	case "mt4", "mt5":
		resp, err = r.oneClickConnectMT(ctx, id, ad, req)
	case "binance", "okx", "bybit", "alpaca":
		resp, err = r.oneClickConnectRestAPI(ctx, id, ad, req)
	default:
		prof := ad.Profile()
		return OneClickConnectResponse{
			OK: true, Connected: true, ModeUsed: prof.Mode, Message: "内置模拟盘已就绪", Broker: prof, Brokers: r.ListProfiles(),
		}, nil
	}
	if err != nil {
		return resp, err
	}
	if resp.Connected && id != "paper" {
		if resp.ModeUsed != "live_sync" {
			pos := resp.Positions
			if pos == nil {
				pctx, pcancel := context.WithTimeout(ctx, 4*time.Second)
				if fetched, perr := ad.GetPositions(pctx); perr == nil {
					pos = fetched
					resp.Positions = fetched
				}
				pcancel()
			}
			if resp.Account != nil {
				enriched := r.EnrichLiveAccountMetrics(id, *resp.Account)
				resp.Account = &enriched
			}
			r.CacheLivePortfolio(id, resp.Account, pos)
		}
		resp.Broker = r.PersistAdapterState(id)
		resp.Brokers = r.ListProfiles()
	}
	return resp, nil
}

func (r *Registry) oneClickConnectCN(ctx context.Context, id string, ad Adapter, req OneClickConnectRequest) (OneClickConnectResponse, error) {
	preset := ResolveCNBroker(req.BrokerBrand)
	style := strings.ToLower(strings.TrimSpace(req.ConnectStyle))
	if style == "" {
		style = "auto_pc"
	}
	meta := map[string]string{
		"brokerBrand": preset.ID,
		"brokerLabel": preset.Name,
	}
	if strings.TrimSpace(req.WebhookURL) != "" {
		meta["webhookUrl"] = strings.TrimSpace(req.WebhookURL)
	}

	// Fast path 1: Zero-plugin 3-second real-account position sync (works for 国投证券 & ALL 100+ Chinese brokers on Win/Mac/Phone App!)
	if style == "live_sync" {
		acct := r.initLiveSyncAccount(id, preset.Name, "CNY", req.InitialCash, req.Holdings)
		prof, err := r.Configure(id, BrokerUpdatePayload{
			Enabled:   true,
			Mode:      "live_sync",
			AccountID: strings.TrimSpace(req.AccountID),
			Meta:      meta,
		})
		if err != nil {
			return OneClickConnectResponse{}, err
		}
		if lb, ok := ad.(*LocalBridgeAdapter); ok {
			lb.setConnected(true, 1, fmt.Sprintf("【%s】免客户端实盘持仓同步已接通（可用资金 ¥%.2f · 独立 T+1 实盘账本）", preset.Name, acct.Cash))
			prof = lb.Profile()
		}
		r.store.AppendAudit("INFO", "BROKER", fmt.Sprintf("一键启用【%s】免客户端实盘同步模式 (%s)", preset.Name, id), fmt.Sprintf("可用资金 ¥%.2f, 同步持仓 %d 只", acct.Cash, len(req.Holdings)))
		return OneClickConnectResponse{
			OK:          true,
			Connected:   true,
			ModeUsed:    "live_sync",
			BrokerLabel: preset.Name,
			Message:     fmt.Sprintf("✅ 已 3 秒接通【%s】实盘同步账户！独立 T+1 账本已隔离模拟盘，总资产 ¥%.2f。", preset.Name, acct.Equity),
			NextSteps: []string{
				"已自动隔离高仿真模拟盘，策略在「一键智驾总览」底部【执行通道】选择本账户即可按真实资金与 T+1 规则运行",
				"若后续在 Windows 上开通了 QMT 或同花顺客户端，随时可在此页一键升级为 PC 后台自动下单",
			},
			Broker:  prof,
			Brokers: r.ListProfiles(),
			Account: &acct,
		}, nil
	}

	// Direct Path 1: Direct Broker HTTP/QMT/PTrade Gateway (Local or Remote — works on BOTH Windows & macOS!)
	if style == "direct_api" {
		ep := strings.TrimRight(strings.TrimSpace(req.Endpoint), "/")
		if ep == "" {
			port := 18668
			if id == "tencent" {
				port = 18666
			}
			ep = fmt.Sprintf("http://127.0.0.1:%d", port)
		}
		if !strings.HasPrefix(ep, "http://") && !strings.HasPrefix(ep, "https://") {
			ep = "http://" + ep
		}
		token := CleanSecretInput(req.APIKey)
		prof, cerr := r.Configure(id, BrokerUpdatePayload{
			Enabled:   true,
			Mode:      "bridge",
			Endpoint:  ep,
			AccountID: strings.TrimSpace(req.AccountID),
			APIKey:    token,
			Meta:      meta,
		})
		if cerr != nil {
			return OneClickConnectResponse{}, cerr
		}
		if lb, ok := ad.(*LocalBridgeAdapter); ok {
			hctx, hcancel := context.WithTimeout(ctx, 4*time.Second)
			_, berr := lb.bridgeRequest(hctx, http.MethodGet, "/health", nil)
			hcancel()
			if berr != nil {
				return OneClickConnectResponse{
					OK:          true,
					Connected:   false,
					ModeUsed:    "direct_api_unreachable",
					BrokerLabel: preset.Name,
					IsAdmin:     syspriv.IsCurrentProcessAdmin(),
					Message:     fmt.Sprintf("未能连上券商实盘网关 %s：%v", ep, berr),
					NextSteps: []string{
						"请确认运行 QMT / 同花顺网关的 Windows 电脑已开机、网关已启动且防火墙已放行对应端口",
						"若设置了鉴权口令（--token），请确认上方口令与启动参数完全一致",
					},
					Broker:  prof,
					Brokers: r.ListProfiles(),
				}, nil
			}
			actx, acancel := context.WithTimeout(ctx, 5*time.Second)
			acct, aerr := ad.GetAccount(actx)
			acancel()
			if aerr != nil {
				return OneClickConnectResponse{
					OK:          true,
					Connected:   false,
					ModeUsed:    "direct_api_error",
					BrokerLabel: preset.Name,
					IsAdmin:     syspriv.IsCurrentProcessAdmin(),
					Message:     fmt.Sprintf("网关在线，但读取【%s】实盘资金失败：%v", preset.Name, aerr),
					Broker:      prof,
					Brokers:     r.ListProfiles(),
				}, nil
			}
			lb.setConnected(true, 1, fmt.Sprintf("【%s】实盘网关直连在线（%s · 总资产 ¥%.2f · 全自动托管下单）", preset.Name, ep, acct.Equity))
			prof = lb.Profile()
			r.store.AppendAudit("INFO", "BROKER", fmt.Sprintf("直连【%s】券商实盘网关成功 (%s)", preset.Name, ep), fmt.Sprintf("总资产 ¥%.2f", acct.Equity))
			return OneClickConnectResponse{
				OK:          true,
				Connected:   true,
				ModeUsed:    "bridge",
				BrokerLabel: preset.Name,
				IsAdmin:     syspriv.IsCurrentProcessAdmin(),
				Message:     fmt.Sprintf("✅ 已全自动直连【%s】券商实盘接口（%s）！总资产 ¥%.2f，现在可直接开启无人值守自动交易！", preset.Name, ep, acct.Equity),
				Broker:      prof,
				Brokers:     r.ListProfiles(),
				Account:     &acct,
			}, nil
		}
	}

	// Direct Path 2: Windows PC Direct Broker Auto-Connect (Live Gateway -> Instant Ready Win32 -> Full Disk/QMT Scan)
	port := 18668
	if id == "tencent" {
		port = 18666
	}
	endpoint := strings.TrimRight(strings.TrimSpace(req.Endpoint), "/")
	if endpoint == "" {
		endpoint = fmt.Sprintf("http://127.0.0.1:%d", port)
	}
	isAutoBrand := strings.TrimSpace(req.BrokerBrand) == "" || strings.EqualFold(strings.TrimSpace(req.BrokerBrand), "auto") || strings.TrimSpace(req.BrokerBrand) == "自动识别"

	// 2a. Instant check: if local/custom QMT/broker gateway is ALREADY online AND authenticated (<1s, zero disk scan!)
	if style != "native_win32" {
		if lb, ok := ad.(*LocalBridgeAdapter); ok {
			pctx, pcancel := context.WithTimeout(ctx, 1800*time.Millisecond)
			_, berr := lb.bridgeRequest(pctx, http.MethodGet, "/health", nil)
			pcancel()
			if berr == nil {
				_, _ = r.Configure(id, BrokerUpdatePayload{
					Enabled:   true,
					Mode:      "bridge",
					Endpoint:  endpoint,
					AccountID: strings.TrimSpace(req.AccountID),
					APIKey:    CleanSecretInput(req.APIKey),
					Meta:      meta,
				})
				actx, acancel := context.WithTimeout(ctx, 5*time.Second)
				acct, aerr := ad.GetAccount(actx)
				acancel()
				if aerr == nil {
					lb.setConnected(true, 1, fmt.Sprintf("【%s】实盘接口已直连（总资产 ¥%.2f · 全自动托管）", preset.Name, acct.Equity))
					return OneClickConnectResponse{
						OK: true, Connected: true, ModeUsed: "bridge", BrokerLabel: preset.Name, IsAdmin: syspriv.IsCurrentProcessAdmin(),
						Message: fmt.Sprintf("✅ 已直连【%s】券商官方实盘接口！总资产 ¥%.2f，支持 100%% 全自动无人值守交易。", preset.Name, acct.Equity),
						Broker:  lb.Profile(), Brokers: r.ListProfiles(), Account: &acct,
					}, nil
				}
			}
		}
	}

	// 2b. Pure Go Native Win32/UIA direct driver (0 Python, 0 pip!) with auto broker-brand identification & explicit elevation detection
	var win32Diag string
	var elevErr *ElevationRequiredError
	var scan LocalEnvScanResult
	scanDone := false
	ensureScan := func() *LocalEnvScanResult {
		if !scanDone {
			scan = ScanLocalTradingEnv(ctx, preset.Name)
			scanDone = true
		}
		return &scan
	}
	tryNativeWin32 := func() (OneClickConnectResponse, bool) {
		if runtime.GOOS != "windows" {
			return OneClickConnectResponse{}, false
		}
		hint := preset.Name
		if isAutoBrand {
			hint = ""
		}
		info := DetectNativeWin32BrokerFor(hint)
		if !info.Found {
			return OneClickConnectResponse{}, false
		}
		// Auto-identify the actual logged-in broker brand when user clicked 1-click auto-connect!
		if isAutoBrand {
			if detected, ok := DetectCNBrokerFromHint(info.WindowTitle, info.ExePath); ok {
				preset = detected
				meta["brokerBrand"] = preset.ID
				meta["brokerLabel"] = preset.Name
			} else if info.ClientKind == "ths_xiadan" {
				meta["brokerBrand"] = "ths_universal"
				meta["brokerLabel"] = "同花顺通用实盘"
				preset.Name = "同花顺通用实盘"
				preset.ShortName = "同花顺实盘"
			}
		}
		readCtx := ctx
		if req.SilentReconnect {
			readCtx = WithSilentWin32Read(ctx)
		} else {
			InvalidateNativeWin32Cache()
		}
		acct, pos, err := NativeWin32ReadPortfolio(readCtx, id, preset.Name)
		if err != nil {
			win32Diag = err.Error()
			if ee, isElev := AsElevationRequired(err); isElev {
				elevErr = ee
			}
			return OneClickConnectResponse{}, false
		}
		prof, _ := r.Configure(id, BrokerUpdatePayload{
			Enabled:   true,
			Mode:      "native_win32",
			AccountID: strings.TrimSpace(req.AccountID),
			Meta:      meta,
		})
		if lb, ok := ad.(*LocalBridgeAdapter); ok {
			lb.setConnected(true, 1, fmt.Sprintf("【%s】原生免Python直连已接管（%s · 总资产 ¥%.2f · %d 只持仓）", preset.Name, info.WindowTitle, acct.Equity, len(pos)))
			prof = lb.Profile()
		}
		if !req.SilentReconnect {
			r.store.AppendAudit("INFO", "BROKER", fmt.Sprintf("原生免Python直连【%s】成功 (%s)", preset.Name, info.WindowTitle), fmt.Sprintf("总资产 ¥%.2f, 持仓 %d 只", acct.Equity, len(pos)))
		}
		return OneClickConnectResponse{
			OK:          true,
			Connected:   true,
			ModeUsed:    "native_win32",
			BrokerLabel: preset.Name,
			IsAdmin:     syspriv.IsCurrentProcessAdmin(),
			Message:     fmt.Sprintf("✅ 已秒连【%s】（%s）！读到真实总资产 ¥%.2f、持仓 %d 只，策略现已自动开启全托管操盘！", preset.Name, info.WindowTitle, acct.Equity, len(pos)),
			Broker:      prof,
			Brokers:     r.ListProfiles(),
			Account:     &acct,
			Positions:   pos,
		}, true
	}

	// Instant fast path: ALWAYS attempt Win32 + UI Automation for ANY running desktop broker window
	// (including integrated terminals like 东财终端/国泰海通富易/华泰专业版/中信至信/海王星/易淘金/智投版/金太阳)
	if style == "native_win32" || (style == "auto_pc" && runtime.GOOS == "windows") {
		hint := preset.Name
		if isAutoBrand {
			hint = ""
		}
		if info := DetectNativeWin32BrokerFor(hint); info.Found && info.ClientKind != "qmt_running" && info.ClientKind != "ptrade_running" && info.ClientKind != "login_dialog" {
			if resp, ok := tryNativeWin32(); ok {
				return resp, nil
			}
			if elevErr != nil {
				return OneClickConnectResponse{
					OK:              true,
					Connected:       false,
					ModeUsed:        "elevation_required",
					BrokerLabel:     preset.Name,
					IsAdmin:         syspriv.IsCurrentProcessAdmin(),
					NeedsElevation:  true,
					ElevatedTarget:  elevErr.Target,
					ElevationReason: elevErr.Reason,
					Message:         elevErr.Reason,
					Broker:          ad.Profile(),
					Brokers:         r.ListProfiles(),
				}, nil
			}
		} else if style == "native_win32" {
			if resp, ok := tryNativeWin32(); ok {
				return resp, nil
			}
			if elevErr != nil {
				return OneClickConnectResponse{
					OK:              true,
					Connected:       false,
					ModeUsed:        "elevation_required",
					BrokerLabel:     preset.Name,
					IsAdmin:         syspriv.IsCurrentProcessAdmin(),
					NeedsElevation:  true,
					ElevatedTarget:  elevErr.Target,
					ElevationReason: elevErr.Reason,
					Message:         elevErr.Reason,
					Broker:          ad.Profile(),
					Brokers:         r.ListProfiles(),
				}, nil
			}
		}
	}

	// Full local environment scan (QMT dirs, xiadan paths, Python, elevated processes) when fast paths didn't immediately connect
	if !(req.SilentReconnect && style == "native_win32") {
		ensureScan()
		if isAutoBrand && scan.DetectedBrokerName != "" {
			if detected, ok := DetectCNBrokerFromHint(scan.DetectedBrokerName); ok {
				preset = detected
				meta["brokerBrand"] = preset.ID
				meta["brokerLabel"] = preset.Name
			}
		}
	}

	// 2c. Try spawning silent managed miniQMT / easytrader bridge if installed on Windows
	qmtPath := strings.TrimSpace(req.ClientPath)
	xiadanPath := ""
	bridgeMode := "auto"
	if style == "qmt" {
		bridgeMode = "qmt"
	} else if style == "ths_tdx" || style == "native_win32" {
		bridgeMode = "universal"
		xiadanPath = qmtPath
		qmtPath = ""
	}
	if qmtPath == "" && len(scan.QMTDirs) > 0 {
		qmtPath = pickMatchedPath(scan.QMTDirs, preset.QMTKeywords)
	}
	if xiadanPath == "" && len(scan.XiadanPaths) > 0 {
		xiadanPath = pickMatchedPath(scan.XiadanPaths, preset.TDXKeywords)
	}
	// Never spawn GUI-automating easytrader during background SilentReconnect (zero focus stealing invariant);
	// miniQMT xtquant IPC is pure background socket communication and safe to respawn silently on startup.
	if req.SilentReconnect {
		xiadanPath = ""
		if qmtPath != "" {
			bridgeMode = "qmt"
		}
	}
	pyBin := scan.QMTPython
	if pyBin == "" {
		pyBin = scan.SystemPython
	}

	if pyBin != "" && (qmtPath != "" || xiadanPath != "") && r.supervisor != nil {
		args := []string{
			"--mode", bridgeMode,
			"--port", fmt.Sprintf("%d", port),
			"--broker-name", preset.Name,
		}
		if qmtPath != "" {
			args = append(args, "--qmt-path", qmtPath)
		}
		if xiadanPath != "" {
			args = append(args, "--xiadan-path", xiadanPath)
		}
		if acc := strings.TrimSpace(req.AccountID); acc != "" {
			args = append(args, "--account-id", acc)
		}
		if err := r.supervisor.StartManaged(id+"_cn", pyBin, "quantpulse_ths_qmt_bridge.py", args); err == nil {
			deadline := time.Now().Add(4500 * time.Millisecond)
			for time.Now().Before(deadline) {
				time.Sleep(350 * time.Millisecond)
				if lb, ok := ad.(*LocalBridgeAdapter); ok {
					if _, berr := lb.bridgeRequest(ctx, http.MethodGet, "/health", nil); berr == nil {
						_, _ = r.Configure(id, BrokerUpdatePayload{
							Enabled:   true,
							Mode:      "bridge",
							Endpoint:  endpoint,
							AccountID: strings.TrimSpace(req.AccountID),
							Meta:      meta,
						})
						if acct, aerr := ad.GetAccount(ctx); aerr == nil {
							_, msg, _ := ad.TestConnectivity(ctx)
							lb.setConnected(true, 1, fmt.Sprintf("【%s】官方 QMT/券商接口已直连（总资产 ¥%.2f · 全自动托管）", preset.Name, acct.Equity))
							return OneClickConnectResponse{
								OK: true, Connected: true, ModeUsed: "bridge", BrokerLabel: preset.Name, IsAdmin: syspriv.IsCurrentProcessAdmin(),
								Message: fmt.Sprintf("✅ 已静默直连【%s】券商官方接口（全自动托管 · 免黑框）！总资产 ¥%.2f。 %s", preset.Name, acct.Equity, msg),
								Scan:    &scan, Broker: lb.Profile(), Brokers: r.ListProfiles(), Account: &acct,
							}, nil
						}
					}
				}
			}
		}
	}

	// 2d. Fallback to Pure Go Native Win32/UIA direct broker window if running on Windows (0 Python needed!)
	if style != "qmt" {
		if resp, ok := tryNativeWin32(); ok {
			return resp, nil
		}
	}

	// Surface elevation requirement clearly if detected via Win32 OR Toolhelp32 process scan!
	if elevErr == nil && scan.NeedsElevation {
		elevErr = &ElevationRequiredError{Target: scan.ElevatedTarget, Reason: scan.ElevationReason}
	}
	if elevErr != nil {
		return OneClickConnectResponse{
			OK:              true,
			Connected:       false,
			ModeUsed:        "elevation_required",
			BrokerLabel:     preset.Name,
			IsAdmin:         syspriv.IsCurrentProcessAdmin(),
			NeedsElevation:  true,
			ElevatedTarget:  elevErr.Target,
			ElevationReason: elevErr.Reason,
			Message:         elevErr.Reason,
			Scan:            &scan,
			Broker:          ad.Profile(),
			Brokers:         r.ListProfiles(),
		}, nil
	}

	// No live broker interface detected yet — return honest, actionable guidance (skip rewriting state during SilentReconnect)
	prof := ad.Profile()
	if !req.SilentReconnect {
		prof, _ = r.Configure(id, BrokerUpdatePayload{
			Enabled:   true,
			Mode:      prof.Mode,
			Endpoint:  endpoint,
			AccountID: strings.TrimSpace(req.AccountID),
			Meta:      meta,
		})
	}
	var nextSteps []string
	if runtime.GOOS == "windows" {
		nextSteps = []string{
			fmt.Sprintf("【推荐 · 免折腾】打开免费「同花顺电脑版」→ 顶部点「委托」→ %s 登录，系统 2 秒自动接管并开启全自动托管买卖", preset.THSNameHint),
			fmt.Sprintf("【机构级最稳】向【%s】客户经理免费开通「迅投 miniQMT 极简版」或「恒生 PTrade」并登录，支持锁屏 24 小时稳定全自动交易", preset.ShortName),
		}
	} else {
		nextSteps = []string{
			fmt.Sprintf("国内 A 股券商官方端（%s miniQMT / 同花顺）仅提供 Windows 版；在 Windows 电脑或云主机启动本软件网关后，展开下方「手动指定连接方式」填地址即可让 Mac 全自动买卖 A 股", preset.ShortName),
			"若希望零客户端立刻全自动实盘，可切到顶部「美股」或「炒币」，直接对接 Alpaca / 币安 / 欧易 / Bybit 官方云端接口",
		}
	}
	failMsg := fmt.Sprintf("暂未检测到已登录的【%s】全自动交易接口：%s", preset.Name, scan.Summary)
	if win32Diag != "" {
		failMsg = win32Diag
	}
	return OneClickConnectResponse{
		OK:          true,
		Connected:   false,
		ModeUsed:    "scan_only",
		BrokerLabel: preset.Name,
		IsAdmin:     syspriv.IsCurrentProcessAdmin(),
		Message:     failMsg,
		NextSteps:   nextSteps,
		Scan:        &scan,
		Broker:      prof,
		Brokers:     r.ListProfiles(),
	}, nil
}

func pickMatchedPath(paths []string, keywords []string) string {
	if len(paths) == 0 {
		return ""
	}
	for _, p := range paths {
		lp := strings.ToLower(p)
		for _, kw := range keywords {
			kw = strings.ToLower(strings.TrimSpace(kw))
			if kw != "" && strings.Contains(lp, kw) {
				return p
			}
		}
	}
	return paths[0]
}

type silentWin32CtxKey struct{}

// WithSilentWin32Read marks ctx so NativeWin32ReadPortfolio strictly uses non-intrusive background reads
// (WM_GETTEXT + read-only COM UI Automation) and NEVER touches foreground focus, hotkeys, or clipboard.
func WithSilentWin32Read(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, silentWin32CtxKey{}, true)
}

// IsSilentWin32Read reports whether ctx requested a 100% focus-free background Win32 portfolio read.
func IsSilentWin32Read(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(silentWin32CtxKey{}).(bool)
	return v
}

type manualOrderRetryCtxKey struct{}

// WithManualOrderRetry marks ctx so explicit user-initiated actions (e.g. clicking "立即检查")
// bypass automatic desktop-order failure backoff and perform a fresh probe/order attempt immediately.
func WithManualOrderRetry(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, manualOrderRetryCtxKey{}, true)
}

// IsManualOrderRetry reports whether ctx represents an explicit user-initiated retry.
func IsManualOrderRetry(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(manualOrderRetryCtxKey{}).(bool)
	return v
}

// HasLiveLocalBrokerEndpointOrWindow performs an ultra-lightweight (<1ms in-memory EnumWindows / fast /health ping,
// zero disk scan, zero subprocess) check to detect when a user opens their desktop broker client after opening QuantPulse.
func (r *Registry) HasLiveLocalBrokerEndpointOrWindow(ctx context.Context, brokerID string) bool {
	id := strings.ToLower(strings.TrimSpace(brokerID))
	ad, err := r.Get(id)
	if err != nil {
		return false
	}
	prof := ad.Profile()
	if !IsDirectExternalBroker(prof) {
		return false
	}
	switch id {
	case "ths", "tencent":
		hint := ""
		if prof.Meta != nil {
			hint = prof.Meta["brokerLabel"]
		}
		if runtime.GOOS == "windows" {
			if info := DetectNativeWin32BrokerFor(hint); info.Found && info.ClientKind != "login_dialog" {
				return true
			}
		}
		if prof.Mode == "bridge" {
			if lb, ok := ad.(*LocalBridgeAdapter); ok {
				pctx, cancel := context.WithTimeout(ctx, 450*time.Millisecond)
				_, berr := lb.bridgeRequest(pctx, http.MethodGet, "/health", nil)
				cancel()
				return berr == nil
			}
		}
		return false
	case "mt4", "mt5":
		commonDir := ""
		if prof.Meta != nil {
			commonDir = prof.Meta["commonDir"]
		}
		if _, ready := FindActiveMTCommonDir(id, commonDir); ready {
			return true
		}
		if lb, ok := ad.(*LocalBridgeAdapter); ok {
			pctx, cancel := context.WithTimeout(ctx, 450*time.Millisecond)
			_, berr := lb.bridgeRequest(pctx, http.MethodGet, "/health", nil)
			cancel()
			return berr == nil
		}
		return false
	case "binance", "okx", "bybit", "alpaca":
		return prof.HasAPIKey
	default:
		return false
	}
}

var (
	autoReconnectMu   sync.Mutex
	autoReconnectLast = map[string]time.Time{}
)

// TryAutoReconnect attempts a cooldown-throttled silent self-healing reconnect for any real broker adapter
// so unattended autopilot strategies automatically recover from transient broker/client drops without human intervention.
func (r *Registry) TryAutoReconnect(ctx context.Context, brokerID string) bool {
	_, ok := r.TryAutoReconnectDetailed(ctx, brokerID, false)
	return ok
}

// TryAutoReconnectDetailed runs a 100% silent reconnect for a previously configured real broker and returns
// the detailed connection response (including live Account, Positions, and any Windows UAC NeedsElevation diagnostic).
func (r *Registry) TryAutoReconnectDetailed(ctx context.Context, brokerID string, bypassCooldown bool) (OneClickConnectResponse, bool) {
	id := strings.ToLower(strings.TrimSpace(brokerID))
	if id == "" || id == "paper" {
		return OneClickConnectResponse{}, false
	}

	autoReconnectMu.Lock()
	if !bypassCooldown {
		if last, ok := autoReconnectLast[id]; ok && time.Since(last) < 20*time.Second {
			autoReconnectMu.Unlock()
			return OneClickConnectResponse{}, false
		}
	}
	autoReconnectLast[id] = time.Now()
	autoReconnectMu.Unlock()

	ad, err := r.Get(id)
	if err != nil {
		return OneClickConnectResponse{}, false
	}
	prof := ad.Profile()
	if !IsDirectExternalBroker(prof) {
		return OneClickConnectResponse{}, false
	}

	rctx, cancel := context.WithTimeout(WithSilentWin32Read(ctx), 8*time.Second)
	defer cancel()

	switch id {
	case "ths", "tencent":
		brand := ""
		if prof.Meta != nil {
			brand = prof.Meta["brokerLabel"]
		}
		style := "auto_pc"
		if prof.Mode == "native_win32" {
			style = "native_win32"
		} else if prof.Endpoint != "" && !strings.Contains(prof.Endpoint, "127.0.0.1") && !strings.Contains(prof.Endpoint, "localhost") {
			style = "direct_api"
		}
		res, cerr := r.OneClickConnect(rctx, OneClickConnectRequest{
			BrokerID:        id,
			BrokerBrand:     brand,
			ConnectStyle:    style,
			AccountID:       prof.AccountID,
			Endpoint:        prof.Endpoint,
			SilentReconnect: true,
		})
		if cerr == nil && res.Connected {
			r.store.AppendAudit("INFO", "BROKER", fmt.Sprintf("全自动看门狗已自愈重连【%s】实盘接口", brand), res.ModeUsed)
			return res, true
		}
		r.MarkDisconnected(id, res.Message)
		return res, false

	case "mt4", "mt5":
		commonDir := ""
		if prof.Meta != nil {
			commonDir = prof.Meta["commonDir"]
		}
		res, cerr := r.OneClickConnect(rctx, OneClickConnectRequest{
			BrokerID:        id,
			ConnectStyle:    "native_mt",
			CommonDir:       commonDir,
			SilentReconnect: true,
		})
		if cerr == nil && res.Connected {
			return res, true
		}
		r.MarkDisconnected(id, res.Message)
		return res, false

	case "binance", "okx", "bybit", "alpaca":
		if !prof.HasAPIKey {
			r.MarkDisconnected(id, "尚未配置 API 密钥")
			return OneClickConnectResponse{}, false
		}
		finalizeRest := func() (OneClickConnectResponse, bool) {
			var acctPtr *types.AccountSnapshot
			var pos []types.Position
			if acct, aerr := ad.GetAccount(rctx); aerr == nil {
				enriched := r.EnrichLiveAccountMetrics(id, acct)
				acctPtr = &enriched
				pos, _ = ad.GetPositions(rctx)
				r.CacheLivePortfolio(id, acctPtr, pos)
			}
			updated := r.PersistAdapterState(id)
			return OneClickConnectResponse{
				OK:        true,
				Connected: true,
				ModeUsed:  updated.Mode,
				Broker:    updated,
				Brokers:   r.ListProfiles(),
				Account:   acctPtr,
				Positions: pos,
			}, true
		}
		_, _, terr := ad.TestConnectivity(rctx)
		if terr == nil {
			return finalizeRest()
		}
		// Auto-discover local proxy if overseas connection dropped due to proxy port change
		if autoPx := AutoDetectLocalProxy(rctx, prof.Endpoint); autoPx != "" && autoPx != prof.ProxyURL {
			_, _ = r.Configure(id, BrokerUpdatePayload{
				Enabled:   true,
				Mode:      prof.Mode,
				Endpoint:  prof.Endpoint,
				ProxyURL:  autoPx,
				AccountID: prof.AccountID,
				Meta:      prof.Meta,
			})
			if _, _, terr2 := ad.TestConnectivity(rctx); terr2 == nil {
				r.store.AppendAudit("INFO", "BROKER", fmt.Sprintf("全自动看门狗已切换代理并重连 %s", strings.ToUpper(id)), autoPx)
				return finalizeRest()
			}
		}
		errMsg := "交易所接口暂未连通"
		if terr != nil {
			errMsg = terr.Error()
		}
		r.MarkDisconnected(id, errMsg)
		return OneClickConnectResponse{}, false
	default:
		return OneClickConnectResponse{}, false
	}
}

func (r *Registry) oneClickConnectMT(ctx context.Context, id string, ad Adapter, req OneClickConnectRequest) (OneClickConnectResponse, error) {
	style := strings.ToLower(strings.TrimSpace(req.ConnectStyle))
	if style == "live_sync" {
		label := strings.ToUpper(id) + " 外汇/黄金实盘同步"
		acct := r.initLiveSyncAccount(id, label, "USD", req.InitialCash, req.Holdings)
		meta := map[string]string{"brokerLabel": label}
		if req.WebhookURL != "" {
			meta["webhookUrl"] = strings.TrimSpace(req.WebhookURL)
		}
		prof, _ := r.Configure(id, BrokerUpdatePayload{Enabled: true, Mode: "live_sync", Meta: meta})
		if lb, ok := ad.(*LocalBridgeAdapter); ok {
			lb.setConnected(true, 1, fmt.Sprintf("%s 实盘同步账户已就绪（余额 $%.2f）", strings.ToUpper(id), acct.Cash))
			prof = lb.Profile()
		}
		return OneClickConnectResponse{
			OK: true, Connected: true, ModeUsed: "live_sync", BrokerLabel: label,
			Message: fmt.Sprintf("✅ 已启用 %s 免插件实盘同步账户（余额 $%.2f）！", strings.ToUpper(id), acct.Cash),
			Broker:  prof, Brokers: r.ListProfiles(), Account: &acct,
		}, nil
	}

	if req.SilentReconnect {
		prof := ad.Profile()
		commonHint := strings.TrimSpace(req.CommonDir)
		if commonHint == "" && prof.Meta != nil {
			commonHint = prof.Meta["commonDir"]
		}
		if commonDir, stateReady := FindActiveMTCommonDir(id, commonHint); stateReady {
			if acct, _, rerr := ReadMTStateFromFile(id, commonDir); rerr == nil {
				if lb, ok := ad.(*LocalBridgeAdapter); ok {
					lb.setConnected(true, 1, fmt.Sprintf("%s 原生免 Python 直连在线（余额 %.2f %s）", strings.ToUpper(id), acct.Equity, acct.Currency))
					prof = lb.Profile()
				}
				return OneClickConnectResponse{
					OK: true, Connected: true, ModeUsed: "native_mt", BrokerLabel: strings.ToUpper(id) + " 原生直连",
					Message: fmt.Sprintf("✅ %s 原生直连已恢复在线（净值 %.2f %s）", strings.ToUpper(id), acct.Equity, acct.Currency),
					Broker:  prof, Brokers: r.ListProfiles(), Account: &acct,
				}, nil
			}
		}
		if lb, ok := ad.(*LocalBridgeAdapter); ok {
			if _, berr := lb.bridgeRequest(ctx, http.MethodGet, "/health", nil); berr == nil {
				if acct, aerr := ad.GetAccount(ctx); aerr == nil {
					lb.setConnected(true, 1, fmt.Sprintf("%s 网关直连在线（净值 %.2f %s）", strings.ToUpper(id), acct.Equity, acct.Currency))
					return OneClickConnectResponse{
						OK: true, Connected: true, ModeUsed: "bridge", BrokerLabel: strings.ToUpper(id),
						Message: "✅ " + strings.ToUpper(id) + " 网关直连在线",
						Broker:  ad.Profile(), Brokers: r.ListProfiles(), Account: &acct,
					}, nil
				}
			}
		}
		offlineMsg := fmt.Sprintf("暂未检测到在线的 %s 终端心跳（请打开 %s 并确认顶部「算法交易/自动交易」已开启）", strings.ToUpper(id), strings.ToUpper(id))
		r.MarkDisconnected(id, offlineMsg)
		return OneClickConnectResponse{
			OK: true, Connected: false, ModeUsed: "offline", BrokerLabel: strings.ToUpper(id),
			Message: offlineMsg, Broker: ad.Profile(), Brokers: r.ListProfiles(),
		}, nil
	}

	eaFilename := "QuantPulse_MT5_Bridge.mq5"
	if id == "mt4" {
		eaFilename = "QuantPulse_MT4_Bridge.mq4"
	}
	var deployed []string
	compiled := 0
	if r.supervisor != nil {
		if eaCode := r.supervisor.GetEmbedded(eaFilename); eaCode != "" {
			deployed, compiled, _ = DeployEmbeddedEA(id, eaFilename, eaCode)
		}
	}

	scan := ScanLocalTradingEnv(ctx, id)
	meta := map[string]string{"brokerLabel": strings.ToUpper(id) + " 原生直连"}
	if strings.TrimSpace(req.CommonDir) != "" {
		meta["commonDir"] = strings.TrimSpace(req.CommonDir)
	}
	prof, _ := r.Configure(id, BrokerUpdatePayload{
		Enabled: true,
		Mode:    "bridge",
		Meta:    meta,
	})

	// 1. Check Native Go Direct Common/Files IPC (zero Python!)
	commonDir, stateReady := FindActiveMTCommonDir(id, meta["commonDir"])
	if stateReady {
		if acct, _, rerr := ReadMTStateFromFile(id, commonDir); rerr == nil {
			if lb, ok := ad.(*LocalBridgeAdapter); ok {
				lb.setConnected(true, 1, fmt.Sprintf("%s 原生免 Python 直连成功！（余额 %.2f %s · 自动适配品种后缀）", strings.ToUpper(id), acct.Equity, acct.Currency))
				prof = lb.Profile()
			}
			return OneClickConnectResponse{
				OK: true, Connected: true, ModeUsed: "native_mt", BrokerLabel: strings.ToUpper(id) + " 原生直连",
				Message:       fmt.Sprintf("✅ %s 原生免 Python 通道已连通！账户净值 %.2f %s（已自动支持 XAUUSDm 等后缀）。", strings.ToUpper(id), acct.Equity, acct.Currency),
				DeployedFiles: deployed,
				Scan:          &scan,
				Broker:        prof,
				Brokers:       r.ListProfiles(),
				Account:       &acct,
			}, nil
		}
	}

	// 2. Also check existing HTTP bridge or try silent MT5 Python bridge if available
	if lb, ok := ad.(*LocalBridgeAdapter); ok {
		if _, berr := lb.bridgeRequest(ctx, http.MethodGet, "/health", nil); berr == nil {
			if _, msg, terr := ad.TestConnectivity(ctx); terr == nil {
				if acct, aerr := ad.GetAccount(ctx); aerr == nil {
					return OneClickConnectResponse{
						OK: true, Connected: true, ModeUsed: "bridge", BrokerLabel: strings.ToUpper(id),
						Message: "✅ " + msg, DeployedFiles: deployed, Scan: &scan, Broker: ad.Profile(), Brokers: r.ListProfiles(), Account: &acct,
					}, nil
				}
			}
		}
		if id == "mt5" && runtime.GOOS == "windows" && scan.SystemPython != "" && r.supervisor != nil {
			if serr := r.supervisor.StartManaged("mt5_py", scan.SystemPython, "quantpulse_mt5_bridge.py", []string{"--port", "18675"}); serr == nil {
				time.Sleep(1200 * time.Millisecond)
				if _, berr := lb.bridgeRequest(ctx, http.MethodGet, "/health", nil); berr == nil {
					if _, msg, terr := ad.TestConnectivity(ctx); terr == nil {
						if acct, aerr := ad.GetAccount(ctx); aerr == nil {
							return OneClickConnectResponse{
								OK: true, Connected: true, ModeUsed: "bridge", BrokerLabel: "MT5 后台直连",
								Message: "✅ 已在后台自动拉起 MT5 通道（免黑框）！ " + msg, DeployedFiles: deployed, Scan: &scan, Broker: ad.Profile(), Brokers: r.ListProfiles(), Account: &acct,
							}, nil
						}
					}
				}
			}
		}
	}

	msg := ""
	if len(deployed) > 0 {
		msg = fmt.Sprintf("✅ 已自动将 %s 安装到您本机的 %d 个 %s 插件目录（自动编译 %d 个）！现在只需在 %s 左侧「导航器」刷新并把插件拖到任意图表、点亮顶部「自动交易」按钮，再点一次本按钮即可免 Python 直接连通！", eaFilename, len(deployed), strings.ToUpper(id), compiled, strings.ToUpper(id))
	} else {
		msg = fmt.Sprintf("暂未在电脑上扫描到正在运行的 %s 终端。如果您已打开 %s，请将 %s 拖入图表并点亮顶部「自动交易」；或者点击下方「启用免插件实盘同步」先跑起来。", strings.ToUpper(id), strings.ToUpper(id), eaFilename)
	}
	r.MarkDisconnected(id, msg)
	return OneClickConnectResponse{
		OK: true, Connected: false, ModeUsed: "ea_deployed", BrokerLabel: strings.ToUpper(id),
		Message:       msg,
		DeployedFiles: deployed,
		NextSteps: []string{
			fmt.Sprintf("在 %s 按 Ctrl+N 打开导航器 → 右键 EA交易 点「刷新」→ 把 %s 拖到任意图表上", strings.ToUpper(id), strings.TrimSuffix(eaFilename, filepath.Ext(eaFilename))),
			"点亮顶部「算法交易 / 自动交易」绿色按钮（确认允许实时自动交易），完全无需安装 Python！",
			"回到此处再点一次「⚡ 一键连接」，1 秒直通实时余额与自动下单",
		},
		Scan: &scan, Broker: ad.Profile(), Brokers: r.ListProfiles(),
	}, nil
}

func (r *Registry) oneClickConnectRestAPI(ctx context.Context, id string, ad Adapter, req OneClickConnectRequest) (OneClickConnectResponse, error) {
	apiKey := CleanSecretInput(req.APIKey)
	apiSecret := CleanSecretInput(req.APISecret)
	passphrase := CleanSecretInput(req.Passphrase)
	proxyURL := strings.TrimSpace(req.ProxyURL)

	desiredMode := strings.ToLower(strings.TrimSpace(req.Mode))
	if desiredMode == "" {
		// Default to live when user is pasting real keys, unless explicitly choosing testnet/paper
		desiredMode = "live"
	}

	endpointFor := func(m string) string {
		switch id {
		case "binance":
			return binanceDefaultEndpoint(m)
		case "bybit":
			return bybitDefaultEndpoint(m)
		case "alpaca":
			if m == "live" {
				return "https://api.alpaca.markets"
			}
			return "https://paper-api.alpaca.markets"
		default:
			return "https://www.okx.com"
		}
	}

	// Snapshot prior working credentials & profile so mistyped/invalid test keys NEVER overwrite a working real account!
	prevProf := ad.Profile()
	prevKey := r.vault.Get("broker." + id + ".apiKey")
	prevSecret := r.vault.Get("broker." + id + ".apiSecret")
	prevPass := r.vault.Get("broker." + id + ".passphrase")

	tryConfigureAndTest := func(m, px string) (int64, string, error) {
		_, cerr := r.Configure(id, BrokerUpdatePayload{
			Enabled:    true,
			Mode:       m,
			Endpoint:   endpointFor(m),
			ProxyURL:   px,
			APIKey:     apiKey,
			APISecret:  apiSecret,
			Passphrase: passphrase,
		})
		if cerr != nil {
			return 0, "", cerr
		}
		tctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		return ad.TestConnectivity(tctx)
	}

	// Step 1: Try configured mode (direct or user-specified proxy)
	_, msg, terr := tryConfigureAndTest(desiredMode, proxyURL)
	detectedProxy := proxyURL

	// Step 2: If network error & no proxy was entered, auto-discover local Clash/v2rayN/Surge proxy!
	if terr != nil && proxyURL == "" && isNetworkError(terr) {
		autoPx := AutoDetectLocalProxy(ctx, endpointFor(desiredMode))
		if autoPx != "" {
			detectedProxy = autoPx
			_, msg, terr = tryConfigureAndTest(desiredMode, autoPx)
		}
	}

	// Step 3: If auth rejected (e.g. user pasted a Testnet/Paper key while Live was selected, or vice-versa), auto-probe opposite environment!
	if terr != nil && !isNetworkError(terr) {
		var altMode string
		switch desiredMode {
		case "live":
			if id == "alpaca" {
				altMode = "paper"
			} else {
				altMode = "testnet"
			}
		case "futures":
			altMode = "futures_testnet"
		case "futures_testnet":
			altMode = "futures"
		default:
			altMode = "live"
		}
		if _, altMsg, altErr := tryConfigureAndTest(altMode, detectedProxy); altErr == nil {
			desiredMode = altMode
			msg = altMsg
			terr = nil
		}
	}

	if terr != nil {
		// Roll back vault credentials & broker profile if connectivity failed so existing live keys are never clobbered!
		if prevKey != "" {
			_ = r.vault.Set("broker."+id+".apiKey", prevKey)
		} else {
			_ = r.vault.Delete("broker." + id + ".apiKey")
		}
		if prevSecret != "" {
			_ = r.vault.Set("broker."+id+".apiSecret", prevSecret)
		} else {
			_ = r.vault.Delete("broker." + id + ".apiSecret")
		}
		if prevPass != "" {
			_ = r.vault.Set("broker."+id+".passphrase", prevPass)
		} else {
			_ = r.vault.Delete("broker." + id + ".passphrase")
		}
		restoreProxy := prevProf.ProxyURL
		if detectedProxy != "" {
			restoreProxy = detectedProxy
		}
		_, _ = r.Configure(id, BrokerUpdatePayload{
			Enabled:   prevProf.Enabled,
			Mode:      prevProf.Mode,
			Endpoint:  prevProf.Endpoint,
			ProxyURL:  restoreProxy,
			AccountID: prevProf.AccountID,
			Meta:      prevProf.Meta,
		})
		var tips []string
		if isNetworkError(terr) {
			tips = append(tips, "国内访问海外交易所需要开启本地代理软件（如 Clash / v2rayN），开启后再点一次一键连接即可自动识别端口")
		} else {
			tips = append(tips, "请核对 API Key / Secret 是否复制完整（OKX 还需填写自设 Passphrase）")
			if id == "binance" {
				tips = append(tips, "币安必须绑定当前出口 IP 才能开通现货/合约交易权限：点下方「一键复制本机出口 IP」粘贴进币安白名单")
			} else if id == "bybit" {
				tips = append(tips, "Bybit V5 需勾选「统一交易账户 (UTA) 读写权限」并确认未触发 IP 白名单限制")
			}
		}
		return OneClickConnectResponse{
			OK: true, Connected: false, ModeUsed: desiredMode, ProxyDetected: detectedProxy,
			Message:   fmt.Sprintf("连接未通过：%v", terr),
			NextSteps: tips,
			Broker:    ad.Profile(), Brokers: r.ListProfiles(),
		}, nil
	}

	acct, _ := ad.GetAccount(ctx)
	extra := ""
	if detectedProxy != "" && proxyURL == "" {
		extra = fmt.Sprintf("（已自动识别本地代理 %s）", detectedProxy)
	}
	return OneClickConnectResponse{
		OK: true, Connected: true, ModeUsed: desiredMode, ProxyDetected: detectedProxy,
		Message: fmt.Sprintf("✅ 一键直连成功！%s %s", msg, extra),
		Broker:  ad.Profile(), Brokers: r.ListProfiles(), Account: &acct,
	}, nil
}

func isNetworkError(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "timeout") ||
		strings.Contains(s, "deadline exceeded") ||
		strings.Contains(s, "connection refused") ||
		strings.Contains(s, "eof") ||
		strings.Contains(s, "no such host") ||
		strings.Contains(s, "reset by peer") ||
		strings.Contains(s, "dial tcp") ||
		strings.Contains(s, "tls")
}

// NormalizeHoldingSymbol turns bare 6-digit A-share or 5-digit HK codes into canonical QuantPulse symbols (e.g. "600519" -> "sh600519").
func NormalizeHoldingSymbol(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "sh") || strings.HasPrefix(low, "sz") || strings.HasPrefix(low, "hk") || strings.HasPrefix(low, "us") {
		if strings.HasPrefix(low, "us") {
			return "us" + strings.ToUpper(s[2:])
		}
		return low
	}
	digitsOnly := true
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			digitsOnly = false
			break
		}
	}
	if digitsOnly && len(s) == 6 {
		if strings.HasPrefix(s, "6") || strings.HasPrefix(s, "5") || strings.HasPrefix(s, "9") {
			return "sh" + s
		}
		return "sz" + s
	}
	if digitsOnly && len(s) == 5 {
		return "hk" + s
	}
	return strings.ToUpper(s)
}

// SyncLiveHoldingsRequest lets zero-client users (e.g. 国投证券手机 App / Mac) batch-add, edit, or remove real holdings & cash.
type SyncLiveHoldingsRequest struct {
	BrokerID    string                 `json:"brokerId"`
	BrokerBrand string                 `json:"brokerBrand,omitempty"`
	UpdateCash  bool                   `json:"updateCash,omitempty"`
	Cash        float64                `json:"cash,omitempty"`
	ReplaceAll  bool                   `json:"replaceAll,omitempty"`
	WebhookURL  string                 `json:"webhookUrl,omitempty"`
	Holdings    []LiveSyncHoldingInput `json:"holdings,omitempty"`
}

// SyncLiveHoldings updates an isolated real-account sync ledger with multiple stocks and enriches live prices immediately.
func (r *Registry) SyncLiveHoldings(ctx context.Context, req SyncLiveHoldingsRequest) (types.AccountSnapshot, []types.Position, []types.BrokerProfile, error) {
	id := strings.ToLower(strings.TrimSpace(req.BrokerID))
	if id == "" || id == "paper" {
		id = "ths"
	}
	ad, err := r.Get(id)
	if err != nil {
		return types.AccountSnapshot{}, nil, nil, err
	}

	snap := r.store.Snapshot()
	existingAcct, hasAcct := snap.LiveSyncAccounts[id]
	existingPosMap := snap.LiveSyncPositions[id]

	label := ""
	if strings.TrimSpace(req.BrokerBrand) != "" {
		label = ResolveCNBroker(req.BrokerBrand).Name
	} else if prof := ad.Profile(); prof.Meta != nil && prof.Meta["brokerLabel"] != "" {
		label = prof.Meta["brokerLabel"]
	} else if hasAcct && existingAcct.BrokerName != "" {
		label = strings.TrimSuffix(existingAcct.BrokerName, " [手机跟单实仓]")
		label = strings.TrimSuffix(label, " [免客户端实盘同步]")
	} else {
		label = ResolveCNBroker("guotou").Name
	}

	currency := "CNY"
	if id == "mt4" || id == "mt5" || id == "binance" || id == "okx" || id == "bybit" || id == "alpaca" {
		currency = "USD"
	}

	posMap := make(map[string]types.Position)
	if !req.ReplaceAll {
		for k, v := range existingPosMap {
			posMap[k] = v
		}
	}

	now := time.Now().UTC().Unix()
	var symsToQuote []string
	seenSym := make(map[string]bool)

	for _, h := range req.Holdings {
		sym := NormalizeHoldingSymbol(h.Symbol)
		if sym == "" {
			continue
		}
		key := strings.ToLower(sym)
		if h.Quantity <= 0 {
			delete(posMap, key)
			continue
		}
		cost := h.AvgCost
		if cost <= 0 {
			if prev, ok := posMap[key]; ok && prev.AvgCost > 0 {
				cost = prev.AvgCost
			}
		}
		mkt := market.ClassifySymbol(sym)
		posMap[key] = types.Position{
			BrokerID:     id,
			Symbol:       sym,
			Market:       mkt,
			Quantity:     h.Quantity,
			AvailableQty: h.Quantity,
			AvgCost:      cost,
			CurrentPrice: cost,
			MarketValue:  h.Quantity * cost,
			OpenedAt:     now - 86400,
			LastBuyDay:   "",
		}
	}

	for _, p := range posMap {
		if !seenSym[p.Symbol] {
			seenSym[p.Symbol] = true
			symsToQuote = append(symsToQuote, p.Symbol)
		}
	}

	// Fetch fresh real-time market quotes so user immediately sees real live price & profit/loss!
	livePrices := make(map[string]float64)
	liveNames := make(map[string]string)
	if len(symsToQuote) > 0 && r.router != nil {
		qctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		quotes := r.router.GetBatchQuotes(qctx, symsToQuote)
		cancel()
		for _, q := range quotes {
			if q.Price > 0 {
				livePrices[strings.ToLower(q.Symbol)] = q.Price
			}
			if q.DisplayName != "" {
				liveNames[strings.ToLower(q.Symbol)] = q.DisplayName
			}
		}
	}

	cash := 100000.0
	if hasAcct {
		cash = existingAcct.Cash
	}
	if req.UpdateCash && req.Cash >= 0 {
		cash = req.Cash
	}

	mv := 0.0
	costBasis := 0.0
	unreal := 0.0
	positions := make([]types.Position, 0, len(posMap))
	for k, p := range posMap {
		if px, ok := livePrices[k]; ok && px > 0 {
			p.CurrentPrice = px
		}
		if p.AvgCost <= 0 && p.CurrentPrice > 0 {
			p.AvgCost = p.CurrentPrice
		}
		if p.CurrentPrice <= 0 {
			p.CurrentPrice = p.AvgCost
		}
		p.MarketValue = p.Quantity * p.CurrentPrice
		p.UnrealizedPnL = (p.CurrentPrice - p.AvgCost) * p.Quantity
		if p.AvgCost > 0 {
			p.UnrealizedPct = (p.CurrentPrice - p.AvgCost) / p.AvgCost * 100.0
		}
		posMap[k] = p
		mv += p.MarketValue
		costBasis += p.Quantity * p.AvgCost
		unreal += p.UnrealizedPnL
		positions = append(positions, p)
	}

	equity := cash + mv
	baseCostEquity := cash + costBasis
	if baseCostEquity <= 0 {
		baseCostEquity = equity
	}
	realized := 0.0
	if hasAcct {
		realized = existingAcct.RealizedPnL
	}
	totalPnl := unreal + realized
	totalPnlPct := 0.0
	if baseCostEquity > 0 {
		totalPnlPct = (totalPnl / baseCostEquity) * 100.0
	}
	peak := equity
	if hasAcct && existingAcct.PeakEquity > peak {
		peak = existingAcct.PeakEquity
	}
	ddPct := 0.0
	if peak > 0 && equity < peak {
		ddPct = (peak - equity) / peak * 100.0
	}

	acct := types.AccountSnapshot{
		BrokerID:      id,
		BrokerName:    label + " [手机跟单实仓]",
		Mode:          "live_sync",
		Currency:      currency,
		InitialEquity: baseCostEquity,
		Cash:          cash,
		MarketValue:   mv,
		Equity:        equity,
		BuyingPower:   cash,
		RealizedPnL:   realized,
		UnrealizedPnL: unreal,
		TodayPnL:      totalPnl,
		TodayPnLPct:   totalPnlPct,
		PeakEquity:    peak,
		DrawdownPct:   ddPct,
		UpdatedAt:     now,
	}

	_ = r.store.Update(func(st *store.PersistedState) {
		if st.LiveSyncAccounts == nil {
			st.LiveSyncAccounts = make(map[string]types.AccountSnapshot)
		}
		if st.LiveSyncPositions == nil {
			st.LiveSyncPositions = make(map[string]map[string]types.Position)
		}
		st.LiveSyncAccounts[id] = acct
		st.LiveSyncPositions[id] = posMap

		// Auto-register holding symbols in watchlist so the 3s live quote ticker always tracks them!
		wlSeen := make(map[string]bool, len(st.Watchlist))
		for _, w := range st.Watchlist {
			wlSeen[strings.ToLower(w.Symbol)] = true
		}
		for k, p := range posMap {
			if !wlSeen[k] {
				name := liveNames[k]
				if name == "" {
					name = p.Symbol
				}
				src := "tencent"
				directCN := true
				if p.Market == types.MarketCrypto {
					src = "binance"
					directCN = false
				} else if p.Market == types.MarketForex {
					src = "mt5"
				}
				st.Watchlist = append(st.Watchlist, store.WatchlistItem{
					Symbol:      p.Symbol,
					Name:        name,
					Market:      p.Market,
					Source:      src,
					DirectChina: directCN,
				})
				wlSeen[k] = true
			}
		}
	})

	meta := map[string]string{
		"brokerBrand": ResolveCNBroker(label).ID,
		"brokerLabel": label,
	}
	if strings.TrimSpace(req.WebhookURL) != "" {
		meta["webhookUrl"] = strings.TrimSpace(req.WebhookURL)
	}
	_, _ = r.Configure(id, BrokerUpdatePayload{
		Enabled: true,
		Mode:    "live_sync",
		Meta:    meta,
	})
	if lb, ok := ad.(*LocalBridgeAdapter); ok {
		lb.setConnected(true, 1, fmt.Sprintf("【%s】手机跟单实仓已同步（%d 只持仓 · 总资产 %.2f）", label, len(positions), acct.Equity))
	}
	r.store.AppendAudit("INFO", "BROKER", fmt.Sprintf("已同步【%s】真实持仓与资金", label), fmt.Sprintf("可用资金 %.2f · 持仓 %d 只", acct.Cash, len(positions)))
	return acct, positions, r.ListProfiles(), nil
}

// MarkLiveSyncToMarket recalculates live prices and real-time profit/loss for a zero-client real-account ledger.
func (r *Registry) MarkLiveSyncToMarket(brokerID string, prices map[string]float64) (types.AccountSnapshot, []types.Position, bool) {
	snap := r.store.Snapshot()
	acct, ok := snap.LiveSyncAccounts[brokerID]
	if !ok {
		return types.AccountSnapshot{}, nil, false
	}
	posMap := snap.LiveSyncPositions[brokerID]
	lowerPrices := make(map[string]float64, len(prices))
	for k, v := range prices {
		if v > 0 {
			lowerPrices[strings.ToLower(k)] = v
		}
	}

	mv := 0.0
	costBasis := 0.0
	unreal := 0.0
	updatedMap := make(map[string]types.Position, len(posMap))
	positions := make([]types.Position, 0, len(posMap))
	todayCN := shanghaiTodayStr()

	for k, p := range posMap {
		if px, exists := lowerPrices[strings.ToLower(p.Symbol)]; exists && px > 0 {
			p.CurrentPrice = px
		}
		if p.CurrentPrice <= 0 {
			p.CurrentPrice = p.AvgCost
		}
		if p.Market == types.MarketCNStock && p.LastBuyDay != "" && p.LastBuyDay != todayCN {
			p.AvailableQty = p.Quantity
		}
		p.MarketValue = p.Quantity * p.CurrentPrice
		p.UnrealizedPnL = (p.CurrentPrice - p.AvgCost) * p.Quantity
		if p.AvgCost > 0 {
			p.UnrealizedPct = (p.CurrentPrice - p.AvgCost) / p.AvgCost * 100.0
		}
		updatedMap[k] = p
		mv += p.MarketValue
		costBasis += p.Quantity * p.AvgCost
		unreal += p.UnrealizedPnL
		positions = append(positions, p)
	}

	acct.MarketValue = mv
	acct.UnrealizedPnL = unreal
	acct.Equity = acct.Cash + mv
	acct.BuyingPower = acct.Cash
	baseEquity := acct.Cash + costBasis
	if baseEquity <= 0 {
		baseEquity = acct.InitialEquity
	}
	if baseEquity <= 0 {
		baseEquity = acct.Equity
	}
	acct.TodayPnL = unreal + acct.RealizedPnL
	if baseEquity > 0 {
		acct.TodayPnLPct = (acct.TodayPnL / baseEquity) * 100.0
	}
	if acct.Equity > acct.PeakEquity {
		acct.PeakEquity = acct.Equity
	}
	if acct.PeakEquity > 0 && acct.Equity < acct.PeakEquity {
		acct.DrawdownPct = (acct.PeakEquity - acct.Equity) / acct.PeakEquity * 100.0
	} else {
		acct.DrawdownPct = 0
	}
	acct.UpdatedAt = time.Now().UTC().Unix()

	_ = r.store.Update(func(st *store.PersistedState) {
		if st.LiveSyncAccounts == nil {
			st.LiveSyncAccounts = make(map[string]types.AccountSnapshot)
		}
		if st.LiveSyncPositions == nil {
			st.LiveSyncPositions = make(map[string]map[string]types.Position)
		}
		st.LiveSyncAccounts[brokerID] = acct
		st.LiveSyncPositions[brokerID] = updatedMap
	})
	return acct, positions, true
}

// initLiveSyncAccount initializes or updates an isolated real-account ledger for zero-plugin live_sync mode.
func (r *Registry) initLiveSyncAccount(brokerID, brokerLabel, currency string, initialCash float64, holdings []LiveSyncHoldingInput) types.AccountSnapshot {
	if initialCash <= 0 {
		initialCash = 100000
	}
	if currency == "" {
		currency = "CNY"
	}
	now := time.Now().UTC().Unix()
	posMap := make(map[string]types.Position, len(holdings))
	var syms []string
	for _, h := range holdings {
		sym := NormalizeHoldingSymbol(h.Symbol)
		if sym == "" || h.Quantity <= 0 {
			continue
		}
		cost := h.AvgCost
		if cost <= 0 {
			cost = 10.0
		}
		mkt := market.ClassifySymbol(sym)
		val := h.Quantity * cost
		posMap[strings.ToLower(sym)] = types.Position{
			BrokerID:     brokerID,
			Symbol:       sym,
			Market:       mkt,
			Quantity:     h.Quantity,
			AvailableQty: h.Quantity, // Pre-existing real holdings are sellable today (T+0)
			AvgCost:      cost,
			CurrentPrice: cost,
			MarketValue:  val,
			OpenedAt:     now - 86400,
			LastBuyDay:   "",
		}
		syms = append(syms, sym)
	}

	// Best-effort live price enrichment so P&L shows up right away
	livePrices := make(map[string]float64)
	if len(syms) > 0 && r.router != nil {
		qctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		for _, q := range r.router.GetBatchQuotes(qctx, syms) {
			if q.Price > 0 {
				livePrices[strings.ToLower(q.Symbol)] = q.Price
			}
		}
		cancel()
	}

	mv := 0.0
	costBasis := 0.0
	unreal := 0.0
	for k, p := range posMap {
		if px, ok := livePrices[k]; ok && px > 0 {
			p.CurrentPrice = px
		}
		p.MarketValue = p.Quantity * p.CurrentPrice
		p.UnrealizedPnL = (p.CurrentPrice - p.AvgCost) * p.Quantity
		if p.AvgCost > 0 {
			p.UnrealizedPct = (p.CurrentPrice - p.AvgCost) / p.AvgCost * 100.0
		}
		posMap[k] = p
		mv += p.MarketValue
		costBasis += p.Quantity * p.AvgCost
		unreal += p.UnrealizedPnL
	}

	equity := initialCash + mv
	baseCostEquity := initialCash + costBasis
	if baseCostEquity <= 0 {
		baseCostEquity = equity
	}
	todayPct := 0.0
	if baseCostEquity > 0 {
		todayPct = (unreal / baseCostEquity) * 100.0
	}
	acct := types.AccountSnapshot{
		BrokerID:      brokerID,
		BrokerName:    brokerLabel + " [手机跟单实仓]",
		Mode:          "live_sync",
		Currency:      currency,
		InitialEquity: baseCostEquity,
		Cash:          initialCash,
		MarketValue:   mv,
		Equity:        equity,
		PeakEquity:    equity,
		BuyingPower:   initialCash,
		UnrealizedPnL: unreal,
		TodayPnL:      unreal,
		TodayPnLPct:   todayPct,
		UpdatedAt:     now,
	}
	_ = r.store.Update(func(st *store.PersistedState) {
		if st.LiveSyncAccounts == nil {
			st.LiveSyncAccounts = make(map[string]types.AccountSnapshot)
		}
		if st.LiveSyncPositions == nil {
			st.LiveSyncPositions = make(map[string]map[string]types.Position)
		}
		st.LiveSyncAccounts[brokerID] = acct
		st.LiveSyncPositions[brokerID] = posMap
	})
	return acct
}
