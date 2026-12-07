package tradewind

import (
	"time"
)

// Level is one price and its resting quantity on one side of an order book, as carried in Depth's Bids and Asks.
type Level struct {
	Price    float64
	Quantity float64
}

// Trade is one executed trade observed on a market feed, carrying exchange, symbol, price, quantity, taker side, and execution time.
type Trade struct {
	Exchange  string
	Symbol    string
	Price     float64
	Quantity  float64
	Side      Side
	Timestamp time.Time
}

// Depth is a snapshot of an order book at one moment.
type Depth struct {
	Exchange  string
	Symbol    string
	Bids      []Level
	Asks      []Level
	Timestamp time.Time
}

// BestBidAsk returns the best bid and best ask price from the snapshot.
// It assumes Bids and Asks are best-first (sorted); it does not sort them.
// Either may be 0 when that side of the book is empty.
func (d *Depth) BestBidAsk() (float64, float64) {
	var bid, ask float64
	if len(d.Bids) > 0 {
		bid = d.Bids[0].Price
	}
	if len(d.Asks) > 0 {
		ask = d.Asks[0].Price
	}
	return bid, ask
}

// Spread returns ask minus bid. It is 0 when either side is empty,
// so 0 conflates an empty book with a zero spread.
func (d *Depth) Spread() float64 {
	bid, ask := d.BestBidAsk()
	if bid == 0 || ask == 0 {
		return 0
	}
	return ask - bid
}

// MidPrice returns the midpoint of best bid and best ask. It is 0 when
// either side is empty, so 0 conflates an empty book with a zero spread.
func (d *Depth) MidPrice() float64 {
	bid, ask := d.BestBidAsk()
	if bid == 0 || ask == 0 {
		return 0
	}
	return (bid + ask) / 2
}

// MarketRules defines exchange precision and lot constraints for a symbol.
type MarketRules struct {
	Symbol      string  `json:"symbol"`
	TickSize    float64 `json:"tick_size"`
	StepSize    float64 `json:"step_size"`
	MinNotional float64 `json:"min_notional"`
	MinQty      float64 `json:"min_qty,omitempty"`
	MaxQty      float64 `json:"max_qty,omitempty"`
}

// NewMarketRules returns the market rules for symbol with the given tick size, step size, and minimum notional; MinQty and MaxQty are left at zero, meaning unset.
func NewMarketRules(symbol string, tickSize, stepSize, minNotional float64) MarketRules {
	return MarketRules{
		Symbol:      symbol,
		TickSize:    tickSize,
		StepSize:    stepSize,
		MinNotional: minNotional,
	}
}
