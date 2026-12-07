package tradewind

import (
	"time"
)

// Direction constants for Setup.Direction.
const (
	DirectionLong  = "LONG"
	DirectionShort = "SHORT"
)

// SetupContext carries the market context recorded with a setup: the
// price and volatility figures the caller observed when the setup was
// formed. It contains no strategy logic; it is data the caller passes
// in. The host may also pass an alpha composite in Analytics, under the
// key "alpha_composite" (fallback "alpha_total"), which the sizer reads
// as the conviction instead of Confidence; see DefaultSizer.
type SetupContext struct {
	Price         float64
	OFI           float64
	Sigma         float64
	RealizedVol   float64
	BaselineSigma float64
	Analytics     map[string]any
}

// Setup is the minimal description of a trading setup that the risk
// manager can size. It is deliberately small: identity, symbol,
// direction, entry zone, stop, targets and the market context above.
// The library never executes a setup and never derives a signal from
// one; ExecuteSetup lives in the host application, not here.
type Setup struct {
	ID         string
	UserID     string
	Symbol     string
	Exchange   string
	Direction  string    // DirectionLong or DirectionShort
	OrderType  OrderType // OrderTypeLimitPassive or OrderTypeMarketableLimit
	EntryZone  [2]float64
	StopLoss   float64
	Targets    []float64
	RiskReward float64
	Confidence float64
	Context    SetupContext
}

// RiskEvent is a single risk-limit event published to the host.
type RiskEvent struct {
	UserID    string
	Type      string
	Value     float64
	Limit     float64
	Message   string
	Timestamp time.Time
}

// SystemStatusEvent reports a trading halt or resume.
type SystemStatusEvent struct {
	Halted   bool
	Reason   string
	HaltType string
	Time     time.Time
}

// PositionCloseRequest asks the host to close a position, for example
// when a risk limit is breached.
type PositionCloseRequest struct {
	UserID    string
	PosID     string
	Symbol    string
	Price     float64
	Reason    string
	Timestamp time.Time
}
