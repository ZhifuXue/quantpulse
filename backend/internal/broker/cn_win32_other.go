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
	ClientKind    string `json:"clientKind"`
	ReadyForTrade bool   `json:"readyForTrade"`
}

func DetectNativeWin32Broker() NativeWin32BrokerInfo {
	return NativeWin32BrokerInfo{Found: false}
}

func InvalidateNativeWin32Cache() {}

func NativeWin32ReadPortfolio(_ context.Context, _, _ string) (types.AccountSnapshot, []types.Position, error) {
	return types.AccountSnapshot{}, nil, fmt.Errorf("本机原生 Windows 券商直连仅支持 Windows 系统；macOS 请使用「远程券商 QMT/PTrade 网关直连」或美股/外汇/加密官方接口")
}

func NativeWin32PlaceOrder(_ context.Context, _ string, _ types.OrderRequest, _ float64) (types.Order, error) {
	return types.Order{}, fmt.Errorf("本机原生 Windows 券商直连仅支持 Windows 系统；macOS 请连接远程券商网关或原生 REST 接口")
}
