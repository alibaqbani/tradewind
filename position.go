package tradewind

import (
	"time"
)

// PositionStatus is a position's lifecycle state: OPEN while the position is active, CLOSED once it has been closed.
type PositionStatus string

// Possible position statuses.
const (
	PositionStatusOpen   PositionStatus = "OPEN"
	PositionStatusClosed PositionStatus = "CLOSED"
)

// Position is one open or closed trading position, carrying entry and current prices, unrealized and realized P&L with entry and exit fees, margin and leverage, liquidation price, stop-loss and take-profit levels, and the lifetime high and low prices.
// Quantity is the authoritative size: Size mirrors Quantity, and positions loaded through Positions take Quantity when the two disagree.
type Position struct {
	ID       string         `json:"id"`
	UserID   string         `json:"user_id"`
	Exchange string         `json:"exchange"`
	Symbol   string         `json:"symbol"`
	Side     PositionSide   `json:"side"`
	Status   PositionStatus `json:"status"`
	Quantity float64        `json:"quantity"`
	Notional float64        `json:"notional"`
	// Deprecated: Size mirrors Quantity and will be removed in v1.0.0; use Quantity.
	Size                 float64   `json:"size"`
	EntryPrice           float64   `json:"entry_price"`
	CurrentPrice         float64   `json:"current_price"`
	UnrealizedPnL        float64   `json:"unrealized_pnl"`
	UnrealizedPnLPct     float64   `json:"unrealized_pnl_pct"`
	RealizedPnL          float64   `json:"realized_pnl"`
	GrossPnL             float64   `json:"gross_pnl"`
	FeeRate              float64   `json:"fee_rate"`
	EntryFee             float64   `json:"entry_fee"`
	ExitFee              float64   `json:"exit_fee"`
	TotalFees            float64   `json:"total_fees"`
	Margin               float64   `json:"margin"`
	Leverage             float64   `json:"leverage"`
	LiquidationPrice     float64   `json:"liquidation_price"`
	StopLoss             float64   `json:"stop_loss"`
	TakeProfit           float64   `json:"take_profit"`
	CloseReason          string    `json:"close_reason,omitempty"`
	HighestPrice         float64   `json:"highest_price"`
	LowestPrice          float64   `json:"lowest_price"`
	IsBreakevenProtected bool      `json:"is_breakeven_protected"`
	RealizedVol          float64   `json:"realized_vol,omitempty"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
}

// normalizeQuantity enforces the Quantity-wins invariant on a loaded
// position: when Quantity is set, Size mirrors it; when only Size is
// set, Quantity takes its value so the two agree.
func normalizeQuantity(p *Position) {
	if p == nil {
		return
	}
	if p.Quantity != 0 {
		p.Size = p.Quantity
	} else {
		p.Quantity = p.Size
	}
}

// CalculateBreakevenStop calculates the cost-covered breakeven stop price including fees and slippage.
// It assumes a maker entry and a taker exit: friction is makerFee + takerFee + slippage.
func (p *Position) CalculateBreakevenStop(makerFee, takerFee, slippage float64) float64 {
	friction := makerFee + takerFee + slippage
	if p.Side == PositionSideShort {
		return p.EntryPrice * (1.0 - friction)
	}

	return p.EntryPrice * (1.0 + friction)
}

// UpdateExtremes updates lifetime high and low prices for the position.
func (p *Position) UpdateExtremes(currentPrice float64) {
	if currentPrice <= 0 {
		return
	}

	if p.HighestPrice == 0 {
		if p.EntryPrice > 0 {
			p.HighestPrice = p.EntryPrice
		} else {
			p.HighestPrice = currentPrice
		}
	}
	if p.LowestPrice == 0 {
		if p.EntryPrice > 0 {
			p.LowestPrice = p.EntryPrice
		} else {
			p.LowestPrice = currentPrice
		}
	}

	if currentPrice > p.HighestPrice {
		p.HighestPrice = currentPrice
	}
	if currentPrice < p.LowestPrice {
		p.LowestPrice = currentPrice
	}
}

// UpdatePnL updates the position's current price and recalculates unrealized P&L.
// The estimated exit fee uses the entry fee rate; the actual exit fee
// depends on how the position closes (maker for a take-profit exit,
// taker otherwise). Closes resolve the exit rate with resolveExitFeeRate,
// which can differ from the entry rate, so the unrealized P&L is an
// estimate until the position closes.
func (p *Position) UpdatePnL(currentPrice float64) {
	p.UpdateExtremes(currentPrice)
	p.CurrentPrice = currentPrice
	qty := p.Quantity
	if qty == 0 {
		qty = p.Size
	}
	p.Quantity = qty
	p.Size = qty

	if p.Side == PositionSideLong {
		p.GrossPnL = (currentPrice - p.EntryPrice) * qty
	} else {
		p.GrossPnL = (p.EntryPrice - currentPrice) * qty
	}

	estExitFee := (currentPrice * qty) * p.FeeRate
	p.UnrealizedPnL = p.GrossPnL - (p.EntryFee + estExitFee)
	p.UnrealizedPnLPct = p.CalculatePnLPct()
}

// CalculatePnLPct calculates the P&L percentage based on net P&L.
func (p *Position) CalculatePnLPct() float64 {
	qty := p.Quantity
	if qty == 0 {
		qty = p.Size
	}
	notional := p.Notional
	if notional == 0 && p.EntryPrice > 0 {
		notional = p.EntryPrice * qty
	}
	if notional == 0 {
		return 0
	}

	pnl := p.UnrealizedPnL
	if p.Status == PositionStatusClosed {
		pnl = p.RealizedPnL
	}

	return (pnl / notional) * 100
}
