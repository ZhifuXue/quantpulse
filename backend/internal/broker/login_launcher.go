package broker

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"quantpulse/internal/types"
)

const thsUniversalDownloadURL = "https://download.10jqka.com.cn/ths/windows/"

// LoginWatchStatus tracks the in-app "登录我的券商账户" auto-launch & background auto-attach watcher.
type LoginWatchStatus struct {
	Active              bool                   `json:"active"`
	BrokerID            string                 `json:"brokerId"`
	BrokerBrand         string                 `json:"brokerBrand"`
	BrokerLabel         string                 `json:"brokerLabel"`
	Phase               string                 `json:"phase"` // idle | launched | awaiting_install | elevation_required | connected | timeout | stopped
	LaunchedExe         string                 `json:"launchedExe,omitempty"`
	OfficialDownloadURL string                 `json:"officialDownloadUrl,omitempty"`
	THSDownloadURL      string                 `json:"thsDownloadUrl"`
	NeedsElevation      bool                   `json:"needsElevation,omitempty"`
	ElevatedTarget      string                 `json:"elevatedTarget,omitempty"`
	ElevationReason     string                 `json:"elevationReason,omitempty"`
	AutopilotStarted    bool                   `json:"autopilotStarted,omitempty"`
	AutopilotMessage    string                 `json:"autopilotMessage,omitempty"`
	AutopilotBots       []types.BotInstance    `json:"autopilotBots,omitempty"`
	Message             string                 `json:"message"`
	StartedAt           int64                  `json:"startedAt,omitempty"`
	ExpiresAt           int64                  `json:"expiresAt,omitempty"`
	ConnectedMode       string                 `json:"connectedMode,omitempty"`
	Account             *types.AccountSnapshot `json:"account,omitempty"`
	Positions           []types.Position       `json:"positions,omitempty"`
}

type loginWatchManager struct {
	mu     sync.Mutex
	status LoginWatchStatus
	cancel context.CancelFunc
}

var globalLoginWatch = &loginWatchManager{
	status: LoginWatchStatus{
		Phase:          "idle",
		THSDownloadURL: thsUniversalDownloadURL,
	},
}

// LoginWatchState returns a thread-safe snapshot of the current login auto-attach watcher.
func (r *Registry) LoginWatchState() LoginWatchStatus {
	globalLoginWatch.mu.Lock()
	defer globalLoginWatch.mu.Unlock()
	return globalLoginWatch.status
}

// StopLoginWatch cancels any active background login watcher cleanly.
func (r *Registry) StopLoginWatch() LoginWatchStatus {
	globalLoginWatch.mu.Lock()
	if globalLoginWatch.cancel != nil {
		globalLoginWatch.cancel()
		globalLoginWatch.cancel = nil
	}
	globalLoginWatch.status.Active = false
	if globalLoginWatch.status.Phase != "connected" {
		globalLoginWatch.status.Phase = "stopped"
		globalLoginWatch.status.Message = "已停止后台自动登录检测"
	}
	st := globalLoginWatch.status
	globalLoginWatch.mu.Unlock()
	return st
}

// LaunchBrokerLogin provides an in-app "登录我的券商账户" entry:
//   - If already logged in on local PC / gateway -> connects immediately.
//   - If target broker runs elevated without QuantPulse Admin -> surfaces NeedsElevation immediately (zero silent fail).
//   - If broker client (.exe) is installed on Windows -> launches its official login window directly AND starts
//     a background auto-attach watcher that automatically connects the instant the user finishes logging in.
//   - If NO broker .exe is installed yet -> returns verified official download links AND starts the background watcher.
func (r *Registry) LaunchBrokerLogin(
	ctx context.Context,
	brokerID string,
	brokerBrand string,
	accountID string,
	endpoint string,
	onUpdate func(st LoginWatchStatus, brokers []types.BrokerProfile),
) LoginWatchStatus {
	if strings.TrimSpace(brokerID) == "" {
		brokerID = "ths"
	}
	preset := ResolveCNBroker(brokerBrand)
	officialURL := preset.OfficialDownloadURL
	if officialURL == "" {
		officialURL = thsUniversalDownloadURL
	}

	// 1. Check if already logged in / reachable right now!
	probeCtx, probeCancel := context.WithTimeout(ctx, 4*time.Second)
	res, err := r.OneClickConnect(probeCtx, OneClickConnectRequest{
		BrokerID:     brokerID,
		BrokerBrand:  preset.Name,
		ConnectStyle: "auto_pc",
		AccountID:    strings.TrimSpace(accountID),
		Endpoint:     strings.TrimSpace(endpoint),
	})
	probeCancel()
	if err == nil && res.NeedsElevation {
		st := LoginWatchStatus{
			Active:              false,
			BrokerID:            brokerID,
			BrokerBrand:         preset.ID,
			BrokerLabel:         preset.Name,
			Phase:               "elevation_required",
			OfficialDownloadURL: officialURL,
			THSDownloadURL:      thsUniversalDownloadURL,
			NeedsElevation:      true,
			ElevatedTarget:      res.ElevatedTarget,
			ElevationReason:     res.ElevationReason,
			Message:             res.Message,
		}
		globalLoginWatch.mu.Lock()
		if globalLoginWatch.cancel != nil {
			globalLoginWatch.cancel()
			globalLoginWatch.cancel = nil
		}
		globalLoginWatch.status = st
		globalLoginWatch.mu.Unlock()
		if onUpdate != nil {
			onUpdate(st, r.ListProfiles())
		}
		return st
	}
	if err == nil && res.Connected {
		var pos []types.Position
		if len(res.Positions) > 0 {
			pos = res.Positions
		} else if ad, aerr := r.Get(brokerID); aerr == nil {
			pctx, pcancel := context.WithTimeout(ctx, 3*time.Second)
			pos, _ = ad.GetPositions(pctx)
			pcancel()
		}
		st := LoginWatchStatus{
			Active:              false,
			BrokerID:            brokerID,
			BrokerBrand:         preset.ID,
			BrokerLabel:         preset.Name,
			Phase:               "connected",
			OfficialDownloadURL: officialURL,
			THSDownloadURL:      thsUniversalDownloadURL,
			Message:             res.Message,
			ConnectedMode:       res.ModeUsed,
			Account:             res.Account,
			Positions:           pos,
		}
		globalLoginWatch.mu.Lock()
		if globalLoginWatch.cancel != nil {
			globalLoginWatch.cancel()
			globalLoginWatch.cancel = nil
		}
		globalLoginWatch.status = st
		globalLoginWatch.mu.Unlock()
		if onUpdate != nil {
			onUpdate(st, r.ListProfiles())
		}
		return st
	}

	// 2. Scan for installed official client executable to launch directly on Windows
	return r.startLoginWatchWithScan(ctx, brokerID, preset, strings.TrimSpace(accountID), strings.TrimSpace(endpoint), res.Scan, res.Message, onUpdate)
}

func (r *Registry) startLoginWatchWithScan(
	ctx context.Context,
	brokerID string,
	preset CNBrokerPreset,
	accountID string,
	endpoint string,
	scan *LocalEnvScanResult,
	prevDiag string,
	onUpdate func(st LoginWatchStatus, brokers []types.BrokerProfile),
) LoginWatchStatus {
	officialURL := preset.OfficialDownloadURL
	if officialURL == "" {
		officialURL = thsUniversalDownloadURL
	}
	if scan == nil {
		s := ScanLocalTradingEnv(ctx, preset.Name)
		scan = &s
	}

	// Check if an elevated broker client blocks non-admin access -> surface immediately, NEVER fail silently!
	if scan.NeedsElevation {
		st := LoginWatchStatus{
			Active:              false,
			BrokerID:            brokerID,
			BrokerBrand:         preset.ID,
			BrokerLabel:         preset.Name,
			Phase:               "elevation_required",
			OfficialDownloadURL: officialURL,
			THSDownloadURL:      thsUniversalDownloadURL,
			NeedsElevation:      true,
			ElevatedTarget:      scan.ElevatedTarget,
			ElevationReason:     scan.ElevationReason,
			Message:             scan.ElevationReason,
		}
		globalLoginWatch.mu.Lock()
		if globalLoginWatch.cancel != nil {
			globalLoginWatch.cancel()
			globalLoginWatch.cancel = nil
		}
		globalLoginWatch.status = st
		globalLoginWatch.mu.Unlock()
		if onUpdate != nil {
			onUpdate(st, r.ListProfiles())
		}
		return st
	}

	// Check if a broker window matching preset is already open so we NEVER spawn a duplicate copy!
	winInfo := DetectNativeWin32BrokerFor(preset.Name)
	launchedExe := ""
	triggeredTradePanel := false
	if runtime.GOOS == "windows" {
		if winInfo.Found && winInfo.ClientKind == "unsupported_tdx" {
			triggeredTradePanel = TriggerNativeBrokerTradePanelFor(preset.Name)
		} else if !winInfo.Found {
			if exe := pickBrokerLoginExecutable(scan, preset); exe != "" {
				cmd := exec.Command(exe)
				cmd.Dir = filepath.Dir(exe)
				if serr := cmd.Start(); serr == nil {
					launchedExe = exe
					go func(c *exec.Cmd) { _ = c.Wait() }(cmd)
				}
			}
		}
	}

	now := time.Now().UTC()
	expires := now.Add(10 * time.Minute)
	phase := "awaiting_install"
	msg := ""
	if triggeredTradePanel {
		phase = "launched"
		label := winInfo.WindowTitle
		if label == "" {
			label = preset.ShortName
		}
		msg = fmt.Sprintf("已检测到运行中的【%s】，正在自动唤起交易面板（如未弹出请按一下 F12 或点顶部「交易」登录资金账号），登完 2 秒自动接管并开启全自动托管！", label)
	} else if launchedExe != "" {
		phase = "launched"
		msg = fmt.Sprintf("已为你打开【%s】官方安全登录窗口（%s）。请在弹出的窗口输入密码登录，登完后 2 秒内软件自动接管并开启全自动交易，不用回来再点！", preset.ShortName, filepath.Base(launchedExe))
	} else if winInfo.Found && strings.TrimSpace(prevDiag) != "" {
		phase = "launched"
		msg = prevDiag
	} else if winInfo.Found {
		phase = "launched"
		label := winInfo.WindowTitle
		if label == "" {
			label = preset.ShortName
		}
		msg = fmt.Sprintf("已检测到您电脑上正在运行的【%s】，正在持续尝试自动接管其资金与持仓；若界面开启了加密保护，也可同时用免费同花顺电脑版或 miniQMT/PTrade 登录同一资金账号实现 100%% 自动下单！", label)
	} else if runtime.GOOS == "windows" {
		msg = fmt.Sprintf("本机暂未检测到运行中的【%s】客户端。你可以直接点下方「3 秒免客户端实盘登录」立刻用，或下载安装免费同花顺/券商客户端后登录，后台正在自动守望，登完 2 秒自动接管并全自动托管！", preset.ShortName)
	} else {
		msg = fmt.Sprintf("当前为 %s 系统（国内 A 股券商官方桌面端仅支持 Windows）。你可以直接点下方「3 秒免客户端实盘登录」立刻实盘跟踪，或登录美股 / 外汇黄金 / 炒币全自动交易！", runtime.GOOS)
	}

	watchCtx, watchCancel := context.WithCancel(context.Background())
	st := LoginWatchStatus{
		Active:              runtime.GOOS == "windows" || strings.TrimSpace(endpoint) != "",
		BrokerID:            brokerID,
		BrokerBrand:         preset.ID,
		BrokerLabel:         preset.Name,
		Phase:               phase,
		LaunchedExe:         launchedExe,
		OfficialDownloadURL: officialURL,
		THSDownloadURL:      thsUniversalDownloadURL,
		Message:             msg,
		StartedAt:           now.Unix(),
		ExpiresAt:           expires.Unix(),
	}

	globalLoginWatch.mu.Lock()
	if globalLoginWatch.cancel != nil {
		globalLoginWatch.cancel()
	}
	globalLoginWatch.cancel = watchCancel
	globalLoginWatch.status = st
	globalLoginWatch.mu.Unlock()

	if onUpdate != nil {
		onUpdate(st, r.ListProfiles())
	}

	// Start lightweight background auto-attach watcher (polls every 3s up to 10m without hammering disk/PowerShell)
	if st.Active {
		go r.runLoginAutoAttachLoop(watchCtx, brokerID, preset, accountID, endpoint, officialURL, expires, onUpdate)
	}
	return st
}

// SmartConnectResponse combines immediate connection result with optional background auto-attach watcher state.
type SmartConnectResponse struct {
	OneClickConnectResponse
	Watch *LoginWatchStatus `json:"watch,omitempty"`
}

// SmartConnect is the single unified 1-button connection entry across all 4 markets:
// tries every direct unattended channel in optimal order, immediately surfaces missing Admin elevation (never silent),
// and for A-shares seamlessly launches login (if not already open) and starts the lightweight auto-attach watcher.
func (r *Registry) SmartConnect(
	ctx context.Context,
	req OneClickConnectRequest,
	onWatchUpdate func(st LoginWatchStatus, brokers []types.BrokerProfile),
) (SmartConnectResponse, error) {
	id := strings.ToLower(strings.TrimSpace(req.BrokerID))
	if id == "" {
		id = "ths"
		req.BrokerID = "ths"
	}

	// Non-CN markets go straight through OneClickConnect (auto EA deploy / auto proxy / auto live-vs-testnet)
	if id != "ths" && id != "tencent" {
		res, err := r.OneClickConnect(ctx, req)
		if err != nil {
			return SmartConnectResponse{}, err
		}
		if res.Connected && len(res.Positions) == 0 {
			if ad, aerr := r.Get(id); aerr == nil {
				pctx, pcancel := context.WithTimeout(ctx, 4*time.Second)
				if pos, perr := ad.GetPositions(pctx); perr == nil {
					res.Positions = pos
				}
				pcancel()
			}
		}
		return SmartConnectResponse{OneClickConnectResponse: res}, nil
	}

	// A-shares: if user explicitly supplied a remote gateway endpoint, try direct_api first; otherwise auto_pc (gateway -> QMT -> Win32/UIA)
	if strings.TrimSpace(req.ConnectStyle) == "" {
		if ep := strings.TrimSpace(req.Endpoint); ep != "" && !strings.Contains(ep, "127.0.0.1") && !strings.Contains(ep, "localhost") {
			req.ConnectStyle = "direct_api"
		} else {
			req.ConnectStyle = "auto_pc"
		}
	}

	res, err := r.OneClickConnect(ctx, req)
	if err != nil {
		return SmartConnectResponse{}, err
	}
	preset := ResolveCNBroker(req.BrokerBrand)
	if res.NeedsElevation {
		watch := LoginWatchStatus{
			Active:              false,
			BrokerID:            id,
			BrokerBrand:         preset.ID,
			BrokerLabel:         preset.Name,
			Phase:               "elevation_required",
			OfficialDownloadURL: preset.OfficialDownloadURL,
			THSDownloadURL:      thsUniversalDownloadURL,
			NeedsElevation:      true,
			ElevatedTarget:      res.ElevatedTarget,
			ElevationReason:     res.ElevationReason,
			Message:             res.Message,
		}
		return SmartConnectResponse{OneClickConnectResponse: res, Watch: &watch}, nil
	}
	if res.Connected {
		if len(res.Positions) == 0 {
			if ad, aerr := r.Get(id); aerr == nil {
				pctx, pcancel := context.WithTimeout(ctx, 4*time.Second)
				if pos, perr := ad.GetPositions(pctx); perr == nil {
					res.Positions = pos
				}
				pcancel()
			}
		}
		watch := LoginWatchStatus{
			Active:              false,
			BrokerID:            id,
			BrokerBrand:         preset.ID,
			BrokerLabel:         preset.Name,
			Phase:               "connected",
			OfficialDownloadURL: preset.OfficialDownloadURL,
			THSDownloadURL:      thsUniversalDownloadURL,
			Message:             res.Message,
			ConnectedMode:       res.ModeUsed,
			Account:             res.Account,
			Positions:           res.Positions,
		}
		return SmartConnectResponse{OneClickConnectResponse: res, Watch: &watch}, nil
	}

	// Not connected yet -> reuse already-computed scan/diagnostics (NO duplicate OneClickConnect or duplicate exe launch!)
	watch := r.startLoginWatchWithScan(ctx, id, preset, strings.TrimSpace(req.AccountID), strings.TrimSpace(req.Endpoint), res.Scan, res.Message, onWatchUpdate)
	if watch.NeedsElevation {
		res.NeedsElevation = true
		res.ElevatedTarget = watch.ElevatedTarget
		res.ElevationReason = watch.ElevationReason
		res.ModeUsed = "elevation_required"
		res.Message = watch.Message
	} else if strings.TrimSpace(watch.Message) != "" && res.ModeUsed == "scan_only" {
		if !strings.Contains(res.Message, "已检测到") && !strings.Contains(res.Message, "加密自绘") && !strings.Contains(res.Message, "控件加密") && !strings.Contains(res.Message, "停留在登录框") && !strings.Contains(res.Message, "管理员身份") && !strings.Contains(res.Message, "极简模式") && !strings.Contains(res.Message, "PTrade") {
			res.Message = watch.Message
		}
	}
	return SmartConnectResponse{OneClickConnectResponse: res, Watch: &watch}, nil
}

func (r *Registry) runLoginAutoAttachLoop(
	ctx context.Context,
	brokerID string,
	preset CNBrokerPreset,
	accountID string,
	endpoint string,
	officialURL string,
	expires time.Time,
	onUpdate func(st LoginWatchStatus, brokers []types.BrokerProfile),
) {
	defer func() {
		if rec := recover(); rec != nil {
			globalLoginWatch.mu.Lock()
			globalLoginWatch.status.Active = false
			globalLoginWatch.status.Phase = "stopped"
			globalLoginWatch.cancel = nil
			globalLoginWatch.mu.Unlock()
		}
	}()

	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	tick := 0

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			tick++
			if time.Now().UTC().After(expires) {
				globalLoginWatch.mu.Lock()
				globalLoginWatch.status.Active = false
				globalLoginWatch.status.Phase = "timeout"
				globalLoginWatch.status.Message = "自动等待登录已超时（10分钟）；完成登录后随时再点一次「立即登录」即可。"
				st := globalLoginWatch.status
				globalLoginWatch.mu.Unlock()
				if onUpdate != nil {
					onUpdate(st, r.ListProfiles())
				}
				return
			}

			// Fast <3ms Win32 check first so idle ticks NEVER spawn PowerShell or scan disks!
			shouldTryFull := endpoint != "" || tick%4 == 0
			if runtime.GOOS == "windows" && !shouldTryFull {
				winInfo := DetectNativeWin32BrokerFor(preset.Name)
				if winInfo.Found && (winInfo.ReadyForTrade || winInfo.Elevated || winInfo.ClientKind == "qmt_running" || winInfo.ClientKind == "modern_broker_ui") {
					shouldTryFull = true
				}
			}
			if !shouldTryFull {
				continue
			}

			tryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			style := "auto_pc"
			if endpoint != "" {
				style = "direct_api"
			}
			res, err := r.OneClickConnect(tryCtx, OneClickConnectRequest{
				BrokerID:     brokerID,
				BrokerBrand:  preset.Name,
				ConnectStyle: style,
				AccountID:    accountID,
				Endpoint:     endpoint,
			})
			cancel()

			if err == nil && res.NeedsElevation {
				st := LoginWatchStatus{
					Active:              false,
					BrokerID:            brokerID,
					BrokerBrand:         preset.ID,
					BrokerLabel:         preset.Name,
					Phase:               "elevation_required",
					OfficialDownloadURL: officialURL,
					THSDownloadURL:      thsUniversalDownloadURL,
					NeedsElevation:      true,
					ElevatedTarget:      res.ElevatedTarget,
					ElevationReason:     res.ElevationReason,
					Message:             res.Message,
				}
				globalLoginWatch.mu.Lock()
				globalLoginWatch.status = st
				globalLoginWatch.cancel = nil
				globalLoginWatch.mu.Unlock()
				if onUpdate != nil {
					onUpdate(st, r.ListProfiles())
				}
				return
			}

			if err == nil && res.Connected {
				var pos []types.Position
				if len(res.Positions) > 0 {
					pos = res.Positions
				} else if ad, aerr := r.Get(brokerID); aerr == nil {
					pctx, pcancel := context.WithTimeout(context.Background(), 3*time.Second)
					pos, _ = ad.GetPositions(pctx)
					pcancel()
				}
				st := LoginWatchStatus{
					Active:              false,
					BrokerID:            brokerID,
					BrokerBrand:         preset.ID,
					BrokerLabel:         preset.Name,
					Phase:               "connected",
					OfficialDownloadURL: officialURL,
					THSDownloadURL:      thsUniversalDownloadURL,
					Message:             fmt.Sprintf("🎉 检测到【%s】登录成功，已自动接管实盘接口并为您开启全自动托管！%s", preset.ShortName, res.Message),
					ConnectedMode:       res.ModeUsed,
					Account:             res.Account,
					Positions:           pos,
				}
				globalLoginWatch.mu.Lock()
				globalLoginWatch.status = st
				globalLoginWatch.cancel = nil
				globalLoginWatch.mu.Unlock()
				if onUpdate != nil {
					onUpdate(st, r.ListProfiles())
				}
				return
			}
		}
	}
}

func pathMatchesKeywords(p string, keywords []string) bool {
	lp := strings.ToLower(strings.ReplaceAll(p, `\`, "/"))
	for _, kw := range keywords {
		lkw := strings.ToLower(strings.TrimSpace(kw))
		if len([]rune(lkw)) >= 2 && strings.Contains(lp, lkw) {
			return true
		}
	}
	return false
}

// pickBrokerLoginExecutable chooses the best installed Windows trading client matching the user's selected broker:
//  1. Broker-matched official QMT (XtMiniQmt.exe / XtItClient.exe)
//  2. Broker-matched xiadan.exe (e.g. 国金独立下单 / 核新PC版)
//  3. Broker-matched standalone trade client (Tc.exe / emtrade.exe / 国投交易 / 独立交易)
//  4. Universal 同花顺 xiadan.exe (100+ brokers)
//  5. Broker-matched integrated desktop terminal (TdxW.exe / mainfree.exe / 富易 / 华泰 / 至信 / 海王星 / 易淘金)
//  6. Any other discovered QMT / standalone / desktop client
func pickBrokerLoginExecutable(scan *LocalEnvScanResult, preset CNBrokerPreset) string {
	if scan == nil {
		return ""
	}
	kws := make([]string, 0, len(preset.Aliases)+len(preset.TDXKeywords)+len(preset.QMTKeywords)+2)
	kws = append(kws, preset.ShortName, preset.Name)
	kws = append(kws, preset.Aliases...)
	kws = append(kws, preset.TDXKeywords...)
	kws = append(kws, preset.QMTKeywords...)

	findQMTExe := func(udir string) string {
		parent := filepath.Dir(udir)
		for _, cand := range []string{
			filepath.Join(parent, "bin.x64", "XtMiniQmt.exe"),
			filepath.Join(parent, "bin.x64", "XtItClient.exe"),
			filepath.Join(parent, "XtMiniQmt.exe"),
		} {
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				return cand
			}
		}
		return ""
	}

	// 1. Prefer official QMT launcher matching the selected broker
	for _, udir := range scan.QMTDirs {
		if pathMatchesKeywords(udir, kws) {
			if exe := findQMTExe(udir); exe != "" {
				return exe
			}
		}
	}

	// 2. Prefer broker-matched xiadan.exe (e.g. 国金独立下单 / 券商定制同花顺)
	for _, p := range scan.XiadanPaths {
		if pathMatchesKeywords(p, kws) {
			return p
		}
	}

	// 3. Prefer broker-matched standalone trade client (Tc.exe / emtrade.exe / 国投交易 / 独立交易)
	var tcMatched, otherMatched, tcAny, otherAny []string
	for _, p := range scan.TDXPaths {
		base := strings.ToLower(filepath.Base(strings.ReplaceAll(p, `\`, "/")))
		isStandalone := base == "tc.exe" || base == "emtrade.exe" || IsStandaloneModernTradeWindow("", p)
		matched := pathMatchesKeywords(p, kws)
		if isStandalone && matched {
			tcMatched = append(tcMatched, p)
		} else if matched {
			otherMatched = append(otherMatched, p)
		} else if isStandalone {
			tcAny = append(tcAny, p)
		} else {
			otherAny = append(otherAny, p)
		}
	}
	if len(tcMatched) > 0 {
		return tcMatched[0]
	}

	// 4. Universal 同花顺 xiadan.exe (supports 100+ brokers with standard stable Win32 controls)
	if len(scan.XiadanPaths) > 0 {
		return scan.XiadanPaths[0]
	}

	// 5. Broker-matched desktop terminal (富易 / 东方财富终端 / 华泰专业版 / 中信至信 / 海王星 / 易淘金等)
	if len(otherMatched) > 0 {
		return otherMatched[0]
	}

	// 6. Any other installed QMT, standalone trade client, or desktop client
	for _, udir := range scan.QMTDirs {
		if exe := findQMTExe(udir); exe != "" {
			return exe
		}
	}
	if len(tcAny) > 0 {
		return tcAny[0]
	}
	if len(otherAny) > 0 {
		return otherAny[0]
	}
	return ""
}
