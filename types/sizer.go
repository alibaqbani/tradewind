package types

import (
	"context"
)

// Sizer computes a position size in USD for a setup. The library ships
// one implementation, DefaultSizer (volatility-scaled sizing); hosts can
// plug in their own formula, for example a Kelly-style sizer, without
// changing the risk manager.
type Sizer interface {
	CalculateSize(ctx context.Context, setup *Setup, accountEquity float64) (float64, error)
}
