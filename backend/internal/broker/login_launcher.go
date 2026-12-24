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
	Phase               string                 `json:"phase"` // idle | launched | awaiting_install | connected | timeout | stopped
	LaunchedExe         string                 `json:"launchedExe,omitempty"`
	OfficialDownloadURL string                 `json:"officialDownloadUrl,omitempty"`
	THSDownloadURL      string                 `json:"thsDownloadUrl"`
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
//   - If broker client (.exe) is installed on Windows -> launches its official login window directly AND starts
//     a background auto-attach watcher that automatically connects the instant the user finishes logging in.
//   - If NO broker .exe is installed yet -> returns verified official download links (broker PC client + free universal
//     同花顺 supporting 100+ brokers including 国投证券) AND starts the background auto-attach watcher so the exact
//     moment the user installs & logs in, QuantPulse automatically takes over with zero extra clicks!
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
	if err == nil && res.Connected {
		var pos []types.Position
		if ad, aerr := r.Get(brokerID); aerr == nil {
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
	scan := res.Scan
	if scan == nil {
		s := ScanLocalTradingEnv(ctx, preset.Name)
		scan = &s
	}

	launchedExe := ""
	if runtime.GOOS == "windows" {
		if exe := pickBrokerLoginExecutable(scan, preset); exe != "" {
			cmd := exec.Command(exe)
			cmd.Dir = filepath.Dir(exe)
			if serr := cmd.Start(); serr == nil {
				launchedExe = exe
				go func(c *exec.Cmd) { _ = c.Wait() }(cmd)
			}
		}
	}

	now := time.Now().UTC()
	expires := now.Add(10 * time.Minute)
	phase := "awaiting_install"
	msg := ""
	if launchedExe != "" {
		phase = "launched"
		msg = fmt.Sprintf("已为你打开【%s】官方安全登录窗口（%s）。请在弹出的窗口输入密码登录，登完后 2 秒内软件自动接管全自动交易，不用回来再点！", preset.ShortName, filepath.Base(launchedExe))
	} else if runtime.GOOS == "windows" {
		msg = fmt.Sprintf("本机暂未检测到已登录的【%s】客户端（受证监会规定，密码须在官方客户端内输入）。点下方获取「免费同花顺电脑版」（1 个软件支持国投等 100+ 券商）并登录，后台正在自动守望，登完 2 秒自动接管！", preset.ShortName)
	} else {
		msg = fmt.Sprintf("当前为 %s 系统（国内 A 股券商官方端仅支持 Windows）。你可以展开下方「手动指定连接方式」填 Windows/云主机网关地址远程全自动买卖 A 股，或切到「美股 / 炒币」免装软件直接全自动交易！", runtime.GOOS)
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

	// Start background auto-attach watcher (polls every 2s up to 10m until login completes)
	if st.Active {
		go r.runLoginAutoAttachLoop(watchCtx, brokerID, preset, strings.TrimSpace(accountID), strings.TrimSpace(endpoint), officialURL, expires, onUpdate)
	}
	return st
}

// SmartConnectResponse combines immediate connection result with optional background auto-attach watcher state.
type SmartConnectResponse struct {
	OneClickConnectResponse
	Watch *LoginWatchStatus `json:"watch,omitempty"`
}

// SmartConnect is the single unified 1-button connection entry across all 4 markets:
// tries every direct unattended channel in optimal order, and for A-shares seamlessly launches login + starts the 2s auto-attach watcher if not logged in yet.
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

	// A-shares: if user explicitly supplied a remote gateway endpoint, try direct_api first; otherwise auto_pc (gateway -> QMT -> Win32)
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
		preset := ResolveCNBroker(req.BrokerBrand)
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

	// Not logged in / reachable yet -> auto-launch matched broker login window & start background 2s auto-attach watcher!
	watch := r.LaunchBrokerLogin(ctx, id, req.BrokerBrand, req.AccountID, req.Endpoint, onWatchUpdate)
	if watch.Phase == "connected" && watch.Account != nil {
		res.Connected = true
		res.ModeUsed = watch.ConnectedMode
		res.Account = watch.Account
		res.Positions = watch.Positions
		res.Message = watch.Message
		res.Brokers = r.ListProfiles()
		return SmartConnectResponse{OneClickConnectResponse: res, Watch: &watch}, nil
	}
	if strings.TrimSpace(watch.Message) != "" && res.ModeUsed == "scan_only" {
		// Preserve specific Win32 incompatible-shell diagnostic when present; otherwise use the helpful watch message
		if !strings.Contains(res.Message, "控件加密") && !strings.Contains(res.Message, "停留在登录框") {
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
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if time.Now().UTC().After(expires) {
				globalLoginWatch.mu.Lock()
				globalLoginWatch.status.Active = false
				globalLoginWatch.status.Phase = "timeout"
				globalLoginWatch.status.Message = "自动等待登录已超时（10分钟）；完成登录后随时再点一次「一键智能连接」即可。"
				st := globalLoginWatch.status
				globalLoginWatch.mu.Unlock()
				if onUpdate != nil {
					onUpdate(st, r.ListProfiles())
				}
				return
			}

			tryCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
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
					Message:             fmt.Sprintf("🎉 检测到【%s】登录成功，已自动接管实盘接口！%s", preset.ShortName, res.Message),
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

func pickBrokerLoginExecutable(scan *LocalEnvScanResult, preset CNBrokerPreset) string {
	if scan == nil {
		return ""
	}
	// 1. Prefer official QMT launcher matching the selected broker (or first QMT if only one exists)
	if len(scan.QMTDirs) > 0 {
		ordered := make([]string, 0, len(scan.QMTDirs))
		best := pickMatchedPath(scan.QMTDirs, preset.QMTKeywords)
		if best != "" {
			ordered = append(ordered, best)
		}
		for _, udir := range scan.QMTDirs {
			if udir != best {
				ordered = append(ordered, udir)
			}
		}
		for _, udir := range ordered {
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
		}
	}
	// 2. Prefer universal 同花顺 xiadan.exe (supports 国投 and 100+ brokers with standard stable controls)
	if len(scan.XiadanPaths) > 0 {
		return scan.XiadanPaths[0]
	}
	// 3. Only fall back to TDX if it explicitly matches the selected broker's keywords
	if len(scan.TDXPaths) > 0 {
		for _, p := range scan.TDXPaths {
			lp := strings.ToLower(p)
			for _, kw := range preset.TDXKeywords {
				kw = strings.ToLower(strings.TrimSpace(kw))
				if kw != "" && strings.Contains(lp, kw) {
					return p
				}
			}
		}
	}
	return ""
}
