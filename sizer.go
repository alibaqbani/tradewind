package tradewind

import (
	"context"
)

// Sizer computes a position size in USD for a setup. The library ships
// one implementation, DefaultSizer (volatility-scaled sizing). The risk
// manager uses DefaultSizer unless WithSizer supplies another one; use
// the interface directly for standalone sizing, for example a
// Kelly-style sizer.
type Sizer interface {
	CalculateSize(ctx context.Context, setup *Setup, accountEquity float64) (float64, error)
}
