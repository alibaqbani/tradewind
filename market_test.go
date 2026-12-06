package tradewind_test

import (
	"testing"

	"github.com/alibaqbani/tradewind"
	"github.com/stretchr/testify/assert"
)

func TestDepthBestBidAsk(t *testing.T) {
	d := &tradewind.Depth{
		Symbol: "BTCUSDT",
		Bids:   []tradewind.Level{{Price: 50000, Quantity: 1}, {Price: 49990, Quantity: 2}},
		Asks:   []tradewind.Level{{Price: 50010, Quantity: 1}, {Price: 50020, Quantity: 2}},
	}
	bid, ask := d.BestBidAsk()
	assert.Equal(t, 50000.0, bid)
	assert.Equal(t, 50010.0, ask)
	assert.Equal(t, 10.0, d.Spread())
	assert.Equal(t, 50005.0, d.MidPrice())
}

func TestDepthEmptyBook(t *testing.T) {
	d := &tradewind.Depth{Symbol: "BTCUSDT"}
	bid, ask := d.BestBidAsk()
	assert.Equal(t, 0.0, bid)
	assert.Equal(t, 0.0, ask)
	assert.Equal(t, 0.0, d.Spread())
	assert.Equal(t, 0.0, d.MidPrice())
}

func TestDepthOneSidedBook(t *testing.T) {
	d := &tradewind.Depth{
		Symbol: "BTCUSDT",
		Bids:   []tradewind.Level{{Price: 50000, Quantity: 1}},
	}
	bid, ask := d.BestBidAsk()
	assert.Equal(t, 50000.0, bid)
	assert.Equal(t, 0.0, ask)
	assert.Equal(t, 0.0, d.Spread())
	assert.Equal(t, 0.0, d.MidPrice())
}
