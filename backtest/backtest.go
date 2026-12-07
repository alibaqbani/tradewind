package backtest

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/alibaqbani/tradewind"
)

var (
	// ErrStoreNil is returned when the engine was built with a nil store.
	ErrStoreNil = errors.New("backtest: history store is nil; pass a non-nil HistoryStore to backtest.NewEngine")
	// ErrNoStrategy is returned when the request carries no strategy.
	ErrNoStrategy = errors.New("backtest: strategy is nil; set Request.Strategy")
	// ErrNoCandles is returned when the store has no candles in the
	// requested range.
	ErrNoCandles = errors.New("backtest: no candles found for the given range; add candles to the store or widen the requested range")
)

// userID is the single paper user the harness trades as.
const userID = "backtest"

// Config tunes a replay. Zero values take the documented defaults.
type Config struct {
	// InitialFunds is the paper funds the replay starts with.
	// Default 10000.
	InitialFunds float64
	// DefaultQuantity is the order size used when an open action sets
	// no quantity. Default 0, which means an open action with no
	// quantity is skipped.
	DefaultQuantity float64
	// Spread is the synthetic book's spread as a fraction of the close
	// price. The book is built around each candle's close, half the
	// spread each side. Default 0.0005.
	Spread float64
	// BookDepth is the quantity on each side of the synthetic book.
	// A deeper book means smaller market impact on entries. Default
	// 1e6.
	BookDepth float64
}

// Request is one replay: a symbol, a time range, a strategy and the
// replay config. Start must not be after End; equal start and end
// replays a single candle.
type Request struct {
	Exchange string
	Symbol   string
	Start    time.Time
	End      time.Time
	Strategy Strategy
	Config   Config
}

// Engine replays historical candles through a strategy against the
// paper-trading engine. It holds only the history store; a Replay
// builds fresh paper services (positions, risk, adapter) so replays
// never share state. The zero value is not usable; use NewEngine.
type Engine struct {
	store HistoryStore
}

// NewEngine returns a replay engine over store; the store is not validated here, so a nil store fails only when Replay runs, with ErrStoreNil.
func NewEngine(store HistoryStore) *Engine {
	return &Engine{store: store}
}

// openPosition is the harness's view of the one open position: the
// position copy it marks, plus the candle time it opened at. Trade
// entry and exit times come from the candles, not the wall clock,
// because the library stamps positions with the time they were saved.
type openPosition struct {
	pos       *tradewind.Position
	entryTime time.Time
}

type replay struct {
	ctx       context.Context
	req       Request
	cfg       Config
	positions *tradewind.Positions
	adapter   *tradewind.SimulatedAdapter
	realised  float64
	totalFees float64
	trades    []Trade
	equity    []EquityPoint
	open      *openPosition
	initial   float64
}

// Replay fails on bad input, on a store error, on a strategy error,
// and on an execution error (for example insufficient funds): a replay
// that cannot execute its strategy is broken, and failing loudly beats
// silently skipping trades.
func (e *Engine) Replay(ctx context.Context, req Request) (*Result, error) {
	if e == nil || e.store == nil {
		return nil, ErrStoreNil
	}
	if req.Strategy == nil {
		return nil, ErrNoStrategy
	}
	if req.Symbol == "" {
		return nil, errors.New("backtest: symbol is required")
	}
	if req.Exchange == "" {
		return nil, errors.New("backtest: exchange is required")
	}
	if req.Start.After(req.End) {
		return nil, errors.New("backtest: start must not be after end")
	}
	cfg := req.Config
	if cfg.InitialFunds <= 0 {
		cfg.InitialFunds = tradewind.DefaultInitialFunds
	}
	if cfg.Spread == 0 {
		cfg.Spread = 0.0005
	}
	if cfg.Spread < 0 || cfg.Spread >= 1 {
		return nil, errors.New("backtest: spread must be between 0 and 1")
	}
	if cfg.DefaultQuantity < 0 {
		return nil, errors.New("backtest: default quantity must not be negative")
	}
	if cfg.BookDepth == 0 {
		cfg.BookDepth = 1e6
	}
	if cfg.BookDepth < 0 {
		return nil, errors.New("backtest: book depth must not be negative")
	}

	candles, err := e.store.Candles(ctx, req.Exchange, req.Symbol, req.Start, req.End)
	if err != nil {
		return nil, fmt.Errorf("backtest: failed to fetch candles: %w", err)
	}
	if len(candles) == 0 {
		return nil, ErrNoCandles
	}
	sort.Slice(candles, func(i, j int) bool {
		return candles[i].Time.Before(candles[j].Time)
	})
	for _, c := range candles {
		if c.Close <= 0 || c.High < c.Low || c.Open < c.Low || c.Open > c.High || c.Close < c.Low || c.Close > c.High || c.Volume < 0 {
			return nil, fmt.Errorf("backtest: invalid candle at %s", c.Time.Format(time.RFC3339))
		}
	}

	positions, adapter, err := newPaperServices(ctx, cfg.InitialFunds)
	if err != nil {
		return nil, err
	}
	defer func() { _ = adapter.Close() }()

	r := &replay{
		ctx:       ctx,
		req:       req,
		cfg:       cfg,
		positions: positions,
		adapter:   adapter,
		initial:   cfg.InitialFunds,
	}

	if err := r.run(candles); err != nil {
		return nil, err
	}

	return r.result(candles), nil
}

// newPaperServices builds the fresh paper services one replay uses: a
// settings store holding the replay's initial funds, positions wired
// to those settings (so entry fees resolve from them), a risk manager
// and a simulated adapter.
func newPaperServices(ctx context.Context, initialFunds float64) (*tradewind.Positions, *tradewind.SimulatedAdapter, error) {
	posStore := tradewind.NewMemPositionStore()
	orderStore := tradewind.NewMemOrderStore()
	settingsStore := tradewind.NewMemSettingsStore()

	settings := tradewind.NewDefaultSettings(userID)
	settings.InitialFunds = initialFunds
	if err := settingsStore.SaveSettings(ctx, settings); err != nil {
		return nil, nil, fmt.Errorf("backtest: failed to save settings: %w", err)
	}

	positions := tradewind.NewPositions(posStore, nil, nil)
	positions.SetSettingsStore(settingsStore)
	risk := tradewind.NewRisk(posStore, settingsStore, nil)

	adapter, err := tradewind.NewSimulatedAdapter(ctx, positions, risk, nil, settingsStore)
	if err != nil {
		return nil, nil, fmt.Errorf("backtest: failed to build adapter: %w", err)
	}
	adapter.SetOrderStore(orderStore)

	return positions, adapter, nil
}

// run walks the candles in order. Per candle: build the synthetic
// book, check stops on the open position, mark it, ask the strategy,
// execute the action, and record the equity point.
func (r *replay) run(candles []Candle) error {
	for i := range candles {
		if err := r.ctx.Err(); err != nil {
			return err
		}
		c := candles[i]

		if err := r.applyBook(c); err != nil {
			return err
		}
		if err := r.checkStops(c); err != nil {
			return err
		}
		r.mark(c)

		action, err := r.req.Strategy.OnCandle(r.ctx, r.state(candles, i))
		if err != nil {
			return fmt.Errorf("backtest: strategy failed: %w", err)
		}
		if err := r.execute(c, action); err != nil {
			return err
		}

		r.mark(c)
		r.equity = append(r.equity, EquityPoint{Time: c.Time, Equity: r.currentEquity()})
	}

	return r.closeAtEnd(candles[len(candles)-1])
}

// applyBook builds the synthetic book for a candle: one deep level
// each side, half the configured spread around the close. A backtest
// has no live depth, so the book is synthetic; the fill price is the
// close adjusted by half the spread, and the taker fee applies.
func (r *replay) applyBook(c Candle) error {
	half := c.Close * r.cfg.Spread / 2
	depth := &tradewind.Depth{
		Exchange:  r.req.Exchange,
		Symbol:    r.req.Symbol,
		Bids:      []tradewind.Level{{Price: c.Close - half, Quantity: r.cfg.BookDepth}},
		Asks:      []tradewind.Level{{Price: c.Close + half, Quantity: r.cfg.BookDepth}},
		Timestamp: c.Time,
	}
	if err := r.adapter.ApplyDepth(depth); err != nil {
		return fmt.Errorf("backtest: failed to apply depth: %w", err)
	}
	return nil
}

// checkStops closes the open position when this candle's range reaches
// its stop or its take-profit. The exit happens at the bracket price.
// When both trigger in the same candle the stop wins.
func (r *replay) checkStops(c Candle) error {
	if r.open == nil {
		return nil
	}
	p := r.open.pos
	hit, exitPrice, reason := stopTriggered(p, c)
	if !hit {
		return nil
	}
	return r.close(c, exitPrice, reason)
}

// Close reasons. They match the library's close reasons, so a
// take-profit exit pays the maker fee, as the library intends; every
// other exit pays the taker fee. The Trade records the same string.
const (
	reasonStopLoss   = "STOP_LOSS"
	reasonTakeProfit = "TAKE_PROFIT"
	reasonStrategy   = "STRATEGY_EXIT"
	reasonEndOfData  = "END_OF_DATA"
)

// stopTriggered reports whether a candle's range reaches a position's
// stop or take-profit, and at which price the exit happens.
func stopTriggered(p *tradewind.Position, c Candle) (bool, float64, string) {
	switch p.Side {
	case tradewind.PositionSideLong:
		if p.StopLoss > 0 && c.Low <= p.StopLoss {
			return true, p.StopLoss, reasonStopLoss
		}
		if p.TakeProfit > 0 && c.High >= p.TakeProfit {
			return true, p.TakeProfit, reasonTakeProfit
		}
	case tradewind.PositionSideShort:
		if p.StopLoss > 0 && c.High >= p.StopLoss {
			return true, p.StopLoss, reasonStopLoss
		}
		if p.TakeProfit > 0 && c.Low <= p.TakeProfit {
			return true, p.TakeProfit, reasonTakeProfit
		}
	}
	return false, 0, ""
}

// mark refreshes the open position's unrealised P&L at a price. It
// marks the harness's own copy: UpdatePrice does not rewrite the
// stored position, so the harness marks its copy directly.
func (r *replay) mark(c Candle) {
	if r.open != nil {
		r.open.pos.UpdatePnL(c.Close)
	}
}

func (r *replay) state(candles []Candle, i int) State {
	s := State{
		Exchange:     r.req.Exchange,
		Symbol:       r.req.Symbol,
		Candles:      candles[:i+1],
		Current:      candles[i],
		InitialFunds: r.initial,
		Equity:       r.currentEquity(),
	}
	if r.open != nil {
		s.Position = r.open.pos
	}
	return s
}

// currentEquity is initial funds plus realised P&L plus the open
// position's unrealised P&L, net of fees as the position reports it.
func (r *replay) currentEquity() float64 {
	equity := r.initial + r.realised
	if r.open != nil {
		equity += r.open.pos.UnrealizedPnL
	}
	return equity
}

func (r *replay) execute(c Candle, action Action) error {
	switch action.Kind {
	case ActionNone:
		return nil
	case ActionOpenLong, ActionOpenShort:
		return r.openPosition(c, action)
	case ActionClose:
		if r.open == nil {
			return nil
		}
		return r.close(c, c.Close, reasonStrategy)
	default:
		return fmt.Errorf("backtest: unknown action kind %q", action.Kind)
	}
}

// openPosition places the entry as a market order through the adapter
// and opens the position from the fill. It is a no-op when a position
// is already open: the harness holds at most one. It is also a no-op
// when the action carries no quantity and no default is configured.
func (r *replay) openPosition(c Candle, action Action) error {
	if r.open != nil {
		return nil
	}
	qty := action.Quantity
	if qty <= 0 {
		qty = r.cfg.DefaultQuantity
	}
	if qty <= 0 {
		return nil
	}

	side := tradewind.SideBuy
	posSide := tradewind.PositionSideLong
	if action.Kind == ActionOpenShort {
		side = tradewind.SideSell
		posSide = tradewind.PositionSideShort
	}

	order, err := r.adapter.PlaceOrder(r.ctx, &tradewind.Order{
		UserID:      userID,
		Exchange:    r.req.Exchange,
		Symbol:      r.req.Symbol,
		Side:        side,
		Type:        tradewind.OrderTypeMarket,
		Quantity:    qty,
		Price:       c.Close,
		TimeInForce: tradewind.TimeInForceGTC,
	})
	if err != nil {
		return fmt.Errorf("backtest: entry order failed: %w", err)
	}
	// Market orders fill asynchronously through the latency buffer:
	// wait for the fill before opening the position from it.
	deadline := time.Now().Add(5 * time.Second)
	for order.Status != tradewind.OrderStatusFilled {
		if time.Now().After(deadline) {
			return fmt.Errorf("backtest: entry order did not fill in time: %s", order.Status)
		}
		time.Sleep(10 * time.Millisecond)
		stored, err := r.adapter.GetOrderStatus(r.ctx, order.ID)
		if err != nil {
			return fmt.Errorf("backtest: entry order status failed: %w", err)
		}
		order = stored
	}
	if order.FilledQty != qty {
		return fmt.Errorf("backtest: entry order did not fill fully: %s, filled %.4f of %.4f",
			order.Status, order.FilledQty, qty)
	}

	pos, err := r.positions.OpenPosition(r.ctx, tradewind.OpenPositionParams{
		UserID:       userID,
		Exchange:     r.req.Exchange,
		Symbol:       r.req.Symbol,
		Side:         posSide,
		EntryPrice:   order.AvgFillPrice,
		Quantity:     order.FilledQty,
		StopLoss:     action.StopLoss,
		TakeProfit:   action.TakeProfit,
		OrderType:    tradewind.OrderTypeMarketableLimit,
		ContextPrice: c.Close,
	})
	if err != nil {
		return fmt.Errorf("backtest: open position failed: %w", err)
	}

	r.open = &openPosition{pos: pos, entryTime: c.Time}
	return nil
}

// close closes the open position at a price and records the trade. The
// exit price the position reports is used: ClosePosition applies the
// library's adverse exit slippage to it. Entry fields are snapshotted
// before the close because ClosePosition mutates the position it is
// given.
func (r *replay) close(c Candle, exitPrice float64, reason string) error {
	open := r.open
	if open == nil {
		return nil
	}

	entryPrice := open.pos.EntryPrice
	qty := open.pos.Quantity
	side := string(open.pos.Side)
	entryTime := open.entryTime

	closed, err := r.positions.ClosePosition(r.ctx, userID, open.pos.ID, exitPrice, reason)
	if err != nil {
		return fmt.Errorf("backtest: close position failed: %w", err)
	}

	pnl := closed.RealizedPnL
	r.trades = append(r.trades, Trade{
		Symbol:          r.req.Symbol,
		Side:            side,
		EntryPrice:      entryPrice,
		ExitPrice:       closed.CurrentPrice,
		Quantity:        qty,
		PnL:             pnl,
		PnLPct:          pnlPct(pnl, entryPrice, qty),
		EntryTime:       entryTime,
		ExitTime:        c.Time,
		DurationSeconds: c.Time.Sub(entryTime).Seconds(),
		Reason:          reason,
	})
	r.realised += pnl
	r.totalFees += closed.TotalFees
	r.open = nil
	return nil
}

// closeAtEnd closes any position still open at the last candle's
// close, so the result is fully realised. The last equity point is
// updated to the post-close equity.
func (r *replay) closeAtEnd(last Candle) error {
	if r.open == nil {
		return nil
	}
	if err := r.close(last, last.Close, reasonEndOfData); err != nil {
		return err
	}
	if len(r.equity) > 0 {
		r.equity[len(r.equity)-1].Equity = r.currentEquity()
	}
	return nil
}

// pnlPct is net P&L as a percentage of the entry notional.
func pnlPct(pnl, entryPrice, qty float64) float64 {
	notional := entryPrice * qty
	if notional == 0 {
		return 0
	}
	return pnl / notional * 100
}

func (r *replay) result(candles []Candle) *Result {
	res := &Result{
		Exchange:     r.req.Exchange,
		Symbol:       r.req.Symbol,
		Start:        candles[0].Time,
		End:          candles[len(candles)-1].Time,
		InitialFunds: r.initial,
		FinalEquity:  r.initial + r.realised,
		NetProfit:    r.realised,
		TotalTrades:  len(r.trades),
		TotalFees:    r.totalFees,
		Trades:       r.trades,
		EquityCurve:  r.equity,
	}
	grossProfit, grossLoss := 0.0, 0.0
	for _, t := range r.trades {
		if t.PnL > 0 {
			res.Wins++
			grossProfit += t.PnL
		} else if t.PnL < 0 {
			res.Losses++
			grossLoss += -t.PnL
		}
		// A breakeven trade (PnL exactly 0) is neither a win nor a
		// loss: a scratch trade is not a losing trade.
	}
	if decided := res.Wins + res.Losses; decided > 0 {
		res.WinRate = float64(res.Wins) / float64(decided)
	}
	res.ProfitFactor = profitFactor(grossProfit, grossLoss)
	res.MaxDrawdown = maxDrawdown(r.equity, r.initial)
	res.SharpeRatio = sharpeRatio(r.equity, periodsPerYear(candles))
	return res
}
