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
		if exe := pickBrokerLoginExecutable(scan); exe != "" {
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
		msg = fmt.Sprintf("已为你打开【%s】官方安全登录窗口（%s）。请在弹出的官方窗口输入密码/验证码登录，登完后本软件将在 2 秒内自动接管全自动交易，无需回来再点配置！", preset.ShortName, filepath.Base(launchedExe))
	} else if runtime.GOOS == "windows" {
		msg = fmt.Sprintf("检测到本机尚未安装【%s】交易端（受证监会安全规定，券商登录密码必须在券商官方端或免费同花顺正版端内输入）。请点击下方一键获取官方正版客户端并登录，本软件已在后台自动守望，登录完成 2 秒内自动接管！", preset.ShortName)
	} else {
		msg = fmt.Sprintf("当前为 %s 系统（国内 A 股券商官方登录端仅支持 Windows）。你可以在下方使用「远程券商网关直连」对接 Windows/云电脑上的 QMT/同花顺，或直接用「美股 Alpaca / 炒币币安欧易」免装任何客户端直接登录交易！", runtime.GOOS)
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
				globalLoginWatch.status.Message = "自动等待登录已超时（10分钟）；完成登录后随时再点一次「立即登录/自动接管」即可。"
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
				if ad, aerr := r.Get(brokerID); aerr == nil {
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

func pickBrokerLoginExecutable(scan *LocalEnvScanResult) string {
	if scan == nil {
		return ""
	}
	// Prefer official QMT launcher if QMT is installed
	for _, udir := range scan.QMTDirs {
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
	if len(scan.XiadanPaths) > 0 {
		return scan.XiadanPaths[0]
	}
	if len(scan.TDXPaths) > 0 {
		return scan.TDXPaths[0]
	}
	return ""
}
