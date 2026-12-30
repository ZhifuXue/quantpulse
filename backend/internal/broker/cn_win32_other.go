//go:build !windows

package broker

import (
	"context"
	"fmt"

	"quantpulse/internal/types"
)

// NativeWin32BrokerInfo stub on non-Windows hosts (macOS / Linux).
type NativeWin32BrokerInfo struct {
	Found         bool   `json:"found"`
	WindowTitle   string `json:"windowTitle"`
	ClientKind    string `json:"clientKind"` // ths_xiadan | tdx_win32 | modern_broker_ui | qmt_running | ptrade_running | login_dialog | unsupported_tdx
	ReadyForTrade bool   `json:"readyForTrade"`
	ExePath       string `json:"exePath,omitempty"`
	ProcessName   string `json:"processName,omitempty"`
	PID           uint32 `json:"pid,omitempty"`
	Elevated      bool   `json:"elevated,omitempty"`
}

func DetectNativeWin32Broker() NativeWin32BrokerInfo {
	return NativeWin32BrokerInfo{Found: false}
}

func DetectNativeWin32BrokerFor(_ string) NativeWin32BrokerInfo {
	return NativeWin32BrokerInfo{Found: false}
}

func InvalidateNativeWin32Cache() {}

func ResetNativeWin32OrderBackoff() {}

func SeedNativeWin32Cache(_ string, _ types.AccountSnapshot, _ []types.Position) {}

func NativeWin32ReadPortfolio(_ context.Context, _, _ string) (types.AccountSnapshot, []types.Position, error) {
	return types.AccountSnapshot{}, nil, fmt.Errorf("本机原生 Windows 券商直连仅支持 Windows 系统；macOS 请使用「远程券商 QMT/PTrade 网关直连」或美股/外汇/加密官方接口")
}

func NativeWin32PlaceOrder(_ context.Context, _ string, _ types.OrderRequest, _ float64) (types.Order, error) {
	return types.Order{}, fmt.Errorf("本机原生 Windows 券商直连仅支持 Windows 系统；macOS 请连接远程券商网关或原生 REST 接口")
}

func NativeWin32CancelOrder(_ context.Context, _, _, _ string) error {
	return fmt.Errorf("本机原生 Windows 撤单仅支持 Windows 系统；macOS 请通过远程券商网关或原生接口撤单")
}

func TriggerNativeBrokerTradePanel() bool {
	return false
}

func TriggerNativeBrokerTradePanelFor(_ string) bool {
	return false
}
