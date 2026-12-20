package broker

import (
	"context"

	"quantpulse/internal/types"
)

// Adapter defines the uniform execution interface implemented by every supported broker / exchange / local bridge.
type Adapter interface {
	ID() string
	Profile() types.BrokerProfile
	TestConnectivity(ctx context.Context) (latencyMs int64, msg string, err error)
	GetAccount(ctx context.Context) (types.AccountSnapshot, error)
	GetPositions(ctx context.Context) ([]types.Position, error)
	PlaceOrder(ctx context.Context, req types.OrderRequest, refPrice float64) (types.Order, error)
	CancelOrder(ctx context.Context, symbol, orderID string) error
}
