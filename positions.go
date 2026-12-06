package papertrade

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"sync"
	"time"

	"github.com/google/uuid"
)

// MarketRules defines exchange precision and lot constraints for a symbol.
type MarketRules struct {
	Symbol      string  `json:"symbol"`
	TickSize    float64 `json:"tick_size"`
	StepSize    float64 `json:"step_size"`
	MinNotional float64 `json:"min_notional"`
	MinQty      float64 `json:"min_qty,omitempty"`
	MaxQty      float64 `json:"max_qty,omitempty"`
}

// NewMarketRules creates a MarketRules value for a symbol.
func NewMarketRules(symbol string, tickSize, stepSize, minNotional float64) MarketRules {
	return MarketRules{
		Symbol:      symbol,
		TickSize:    tickSize,
		StepSize:    stepSize,
		MinNotional: minNotional,
	}
}

// Publisher defines the interface for position-related event broadcasting.
type Publisher interface {
	PublishPositionEvent(ctx context.Context, pos *Position, eventType string) error
}

// PositionWatcher is notified of price updates for an open position, for
// example by the risk enforcer. It is separate from PriceWatcher
// (interfaces.go), which subscribes to price ticks.
type PositionWatcher interface {
	OnPriceUpdate(ctx context.Context, p *Position, price float64)
}

var (
	ErrPositionNil          = errors.New("position cannot be nil")
	ErrPositionClosed       = errors.New("position is already closed")
	ErrUserIDRequired       = errors.New("userID is required for reset")
	ErrInvalidStopLoss      = errors.New("new stop loss must be strictly more favorable than current stop loss")
	ErrInvalidQuantity      = errors.New("close quantity must be greater than zero")
	ErrMinNotionalUnmet     = errors.New("minimum notional requirement not met")
	ErrPriceDeviation       = errors.New("entry price deviates excessively from market reference price")
	ErrInvalidBracketPrices = errors.New("bracket order prices violate directional bounds")
)

// Positions handles opening and closing of positions.
type Positions struct {
	store         PositionStore
	publisher     Publisher
	journaler     Journaler
	settingsStore SettingsStore
	feeProvider   FeeProvider
	watchers      []PositionWatcher

	latestPrices map[string]float64
	priceMu      sync.RWMutex

	lastPriceBroadcast map[string]time.Time
	broadcastMu        sync.Mutex

	rules   map[string]MarketRules
	rulesMu sync.RWMutex
}

func isNilStore(s PositionStore) bool {
	if s == nil {
		return true
	}
	v := reflect.ValueOf(s)

	return v.Kind() == reflect.Pointer && v.IsNil()
}

func (m *Positions) ensureStore() PositionStore {
	if m == nil {
		return NewMemPositionStore()
	}
	if m.store == nil || isNilStore(m.store) {
		m.store = NewMemPositionStore()
	}

	return m.store
}

// NewPositions creates a new Positions manager.
func NewPositions(store PositionStore, publisher Publisher, journaler Journaler) *Positions {
	if store == nil || isNilStore(store) {
		store = NewMemPositionStore()
	}

	return &Positions{
		store:              store,
		publisher:          publisher,
		journaler:          journaler,
		watchers:           make([]PositionWatcher, 0),
		latestPrices:       make(map[string]float64),
		lastPriceBroadcast: make(map[string]time.Time),
		rules:              make(map[string]MarketRules),
	}
}

// SetPrecisionRules stores precision rules for a symbol.
func (m *Positions) SetPrecisionRules(rule MarketRules) {
	m.rulesMu.Lock()
	defer m.rulesMu.Unlock()
	if m.rules == nil {
		m.rules = make(map[string]MarketRules)
	}
	m.rules[rule.Symbol] = rule
}

// GetPrecisionRule retrieves precision rules for a symbol.
func (m *Positions) GetPrecisionRule(symbol string) (MarketRules, bool) {
	m.rulesMu.RLock()
	defer m.rulesMu.RUnlock()
	rule, exists := m.rules[symbol]

	return rule, exists
}

func clampValueToIncrement(val, increment float64, isRound bool) float64 {
	if increment <= 0 || val <= 0 {
		return val
	}
	var steps float64
	if isRound {
		steps = math.Round(val / increment)
	} else {
		steps = math.Floor(val/increment + 1e-12)
	}
	res := steps * increment
	res = math.Round(res*1e8) / 1e8

	return res
}

func (m *Positions) clampEntryAndQuantity(symbol string, rawEntryPrice, rawQuantity float64) (clampedPrice, clampedQty float64, err error) {
	rule, exists := m.GetPrecisionRule(symbol)
	if !exists {
		return rawEntryPrice, rawQuantity, nil
	}

	clampedPrice = rawEntryPrice
	if rule.TickSize > 0 && rawEntryPrice > 0 {
		clampedPrice = clampValueToIncrement(rawEntryPrice, rule.TickSize, true)
	}

	clampedQty = rawQuantity
	if rule.StepSize > 0 && rawQuantity > 0 {
		clampedQty = clampValueToIncrement(rawQuantity, rule.StepSize, false)
	}

	if rule.MinNotional > 0 && (clampedPrice*clampedQty) < rule.MinNotional-1e-9 {
		return 0, 0, ErrMinNotionalUnmet
	}

	return clampedPrice, clampedQty, nil
}

// SetSettingsStore sets the settings store for fee and slippage retrieval.
func (m *Positions) SetSettingsStore(s SettingsStore) {
	m.settingsStore = s
}

// SetFeeProvider sets the fee provider for exchange fee rate retrieval.
func (m *Positions) SetFeeProvider(fp FeeProvider) {
	m.feeProvider = fp
}

// AddWatcher registers a new price watcher.
func (m *Positions) AddWatcher(w PositionWatcher) {
	m.watchers = append(m.watchers, w)
}

func validatePriceSanity(contextPrice, entryPrice float64) error {
	if contextPrice > 0 && entryPrice > 0 {
		if math.Abs(entryPrice-contextPrice)/contextPrice > 0.10 {
			return fmt.Errorf("%w: entry price %.4f deviates >10%% from context market price %.4f",
				ErrPriceDeviation, entryPrice, contextPrice)
		}
	}

	return nil
}

func validateBracketSanity(side PositionSide, entryPrice, stopLoss, takeProfit float64) error {
	switch side {
	case PositionSideLong:
		if stopLoss != 0 && stopLoss >= entryPrice {
			return fmt.Errorf("%w: long position stop loss %.4f must be strictly less than entry price %.4f", ErrInvalidBracketPrices, stopLoss, entryPrice)
		}
		if takeProfit != 0 && takeProfit <= entryPrice {
			return fmt.Errorf("%w: long position take profit %.4f must be strictly greater than entry price %.4f", ErrInvalidBracketPrices, takeProfit, entryPrice)
		}
	case PositionSideShort:
		if stopLoss != 0 && stopLoss <= entryPrice {
			return fmt.Errorf("%w: short position stop loss %.4f must be strictly greater than entry price %.4f", ErrInvalidBracketPrices, stopLoss, entryPrice)
		}
		if takeProfit != 0 && takeProfit >= entryPrice {
			return fmt.Errorf("%w: short position take profit %.4f must be strictly less than entry price %.4f", ErrInvalidBracketPrices, takeProfit, entryPrice)
		}
	}

	return nil
}

func (m *Positions) buildPositionFromParams(ctx context.Context, params OpenPositionParams, entryPrice, quantity, notional float64) *Position {
	effectiveNotional := entryPrice * quantity
	if effectiveNotional <= 0 {
		effectiveNotional = notional
	}

	feeRate := m.resolveFeeRate(ctx, params.UserID, params.Exchange, params.Symbol, params.OrderType)
	entryFee := effectiveNotional * feeRate

	return &Position{
		ID:           uuid.NewString(),
		UserID:       params.UserID,
		Exchange:     params.Exchange,
		Symbol:       params.Symbol,
		Side:         params.Side,
		Status:       PositionStatusOpen,
		Notional:     effectiveNotional,
		Quantity:     quantity,
		Size:         quantity,
		EntryPrice:   entryPrice,
		CurrentPrice: entryPrice,
		FeeRate:      feeRate,
		EntryFee:     entryFee,
		StopLoss:     params.StopLoss,
		TakeProfit:   params.TakeProfit,
		HighestPrice: entryPrice,
		LowestPrice:  entryPrice,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
}

func (m *Positions) saveNewPosition(ctx context.Context, params OpenPositionParams, p *Position) error {
	store := m.ensureStore()

	return store.WithTx(ctx, func(txCtx context.Context) error {
		if err := store.Save(txCtx, params.UserID, p); err != nil {
			return fmt.Errorf("failed to save new position: %w", err)
		}

		if m.journaler != nil {
			if err := m.journaler.LogEntry(txCtx, p); err != nil {
				return fmt.Errorf("failed to log trade entry in journal: %w", err)
			}
		}

		return nil
	})
}

// OpenPosition creates and persists a new position from order parameters.
func (m *Positions) OpenPosition(ctx context.Context, params OpenPositionParams) (*Position, error) {
	rawEntryPrice := params.EntryPrice
	rawQuantity := params.Quantity
	if rawQuantity <= 0 && rawEntryPrice > 0 {
		rawQuantity = params.Notional / rawEntryPrice
	}

	entryPrice, quantity, err := m.clampEntryAndQuantity(params.Symbol, rawEntryPrice, rawQuantity)
	if err != nil {
		return nil, err
	}

	if err := validatePriceSanity(params.ContextPrice, entryPrice); err != nil {
		return nil, err
	}

	p := m.buildPositionFromParams(ctx, params, entryPrice, quantity, params.Notional)

	if err := validateBracketSanity(p.Side, p.EntryPrice, p.StopLoss, p.TakeProfit); err != nil {
		return nil, err
	}

	if err := m.saveNewPosition(ctx, params, p); err != nil {
		return nil, err
	}

	if m.publisher != nil {
		if err := m.publisher.PublishPositionEvent(ctx, p, EventTypeOpened); err != nil {
			logError(ctx, "Failed to publish POSITION_OPENED", "error", err, "id", p.ID)
		}
	}
	logActivity(ctx, "EXECUTION", "INFO", fmt.Sprintf("Opened %s position for %s at %.4f", p.Side, p.Symbol, p.EntryPrice), p.Symbol, map[string]any{"notional": p.Notional, "quantity": p.Quantity})

	return p, nil
}

func (m *Positions) resolveFeeFromSettings(ctx context.Context, userID string, isMaker bool) (float64, bool) {
	if m.settingsStore == nil {
		return 0, false
	}
	set, err := m.settingsStore.GetSettings(ctx, userID)
	if err != nil || set == nil {
		return 0, false
	}
	if isMaker && set.MakerFeeRate > 0 {
		return set.MakerFeeRate, true
	}
	if !isMaker && set.TakerFeeRate > 0 {
		return set.TakerFeeRate, true
	}

	return 0, false
}

func (m *Positions) resolveFeeFromProvider(ctx context.Context, userID, exchange, symbol string, isMaker bool) (float64, bool) {
	if m.feeProvider == nil {
		return 0, false
	}
	rates, err := m.feeProvider.GetFeeRates(ctx, userID, exchange, symbol)
	if err != nil {
		return 0, false
	}
	if isMaker {
		return rates.Maker, true
	}

	return rates.Taker, true
}

func (m *Positions) resolveFeeRate(ctx context.Context, userID, exchange, symbol, orderType string) float64 {
	isMaker := orderType == OrderTypeLimitPassive

	if rate, ok := m.resolveFeeFromSettings(ctx, userID, isMaker); ok {
		return rate
	}
	if rate, ok := m.resolveFeeFromProvider(ctx, userID, exchange, symbol, isMaker); ok {
		return rate
	}

	return 0.0
}

func (m *Positions) resolveExitFeeRate(ctx context.Context, p *Position, reason string) float64 {
	exitOrderType := OrderTypeMarketableLimit
	if reason == "TAKE_PROFIT" {
		exitOrderType = OrderTypeLimitPassive
	}

	rate := m.resolveFeeRate(ctx, p.UserID, p.Exchange, p.Symbol, exitOrderType)
	if rate == 0 && p.FeeRate > 0 {
		return p.FeeRate
	}

	return rate
}

// ClosePosition marks a position as closed and calculates realized P&L.
func (m *Positions) ClosePosition(ctx context.Context, userID, id string, price float64, reason string) (*Position, error) {
	store := m.ensureStore()
	p, err := store.Get(ctx, userID, id)
	if err != nil {
		return nil, fmt.Errorf("failed to get position %s: %w", id, err)
	}

	if p.Status == PositionStatusClosed {
		return nil, fmt.Errorf("%w: %s", ErrPositionClosed, id)
	}

	price = m.resolveClosePrice(ctx, p, price)
	m.updateClosedPositionFields(ctx, p, price, reason)

	// Use Transaction for Atomicity
	err = store.WithTx(ctx, func(txCtx context.Context) error {
		if err := store.Save(txCtx, userID, p); err != nil {
			return fmt.Errorf("failed to save closed position: %w", err)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	// Publish Event AFTER successful transaction
	if m.publisher != nil {
		if err := m.publisher.PublishPositionEvent(ctx, p, EventTypeClosed); err != nil {
			logError(ctx, "Failed to publish POSITION_CLOSED", "error", err, "id", p.ID)
		}
	}
	logActivity(ctx, "EXECUTION", "INFO", fmt.Sprintf("Closed %s position for %s (Reason: %s)", p.Side, p.Symbol, reason), p.Symbol, map[string]any{"realized_pnl": p.RealizedPnL, "close_price": p.CurrentPrice})

	return p, nil
}

func (m *Positions) resolveClosePrice(ctx context.Context, p *Position, price float64) float64 {
	resolvedPrice := price
	if resolvedPrice == 0 {
		m.priceMu.RLock()
		lp, ok := m.latestPrices[p.Symbol]
		m.priceMu.RUnlock()

		if ok {
			resolvedPrice = lp
		} else {
			resolvedPrice = p.CurrentPrice // Fallback to last known price in position
		}
	}

	return m.applyAdverseExitSlippage(ctx, p, resolvedPrice)
}

func (m *Positions) applyAdverseExitSlippage(ctx context.Context, p *Position, price float64) float64 {
	// Paper-only library: slippage always applies.
	slippage := 0.001
	if m.settingsStore != nil {
		if set, err := m.settingsStore.GetSettings(ctx, p.UserID); err == nil && set != nil {
			slippage = set.Slippage
		}
	}

	if slippage <= 0 {
		return price
	}

	if p.Side == PositionSideLong {
		return price * (1 - slippage)
	} else if p.Side == PositionSideShort {
		return price * (1 + slippage)
	}

	return price
}

func (m *Positions) updateClosedPositionFields(ctx context.Context, p *Position, price float64, reason string) {
	p.Status = PositionStatusClosed
	p.CurrentPrice = price
	p.CloseReason = reason
	p.UpdatedAt = time.Now()

	qty := p.Quantity
	if qty == 0 {
		qty = p.Size
	}

	exitFeeRate := m.resolveExitFeeRate(ctx, p, reason)
	p.ExitFee = (price * qty) * exitFeeRate
	p.TotalFees = p.EntryFee + p.ExitFee

	if p.Side == PositionSideLong {
		p.GrossPnL = (price - p.EntryPrice) * qty
	} else {
		p.GrossPnL = (p.EntryPrice - price) * qty
	}

	p.RealizedPnL = p.GrossPnL - p.TotalFees
	p.UnrealizedPnL = 0
}

// ResetPaperWallet clears all simulated trading data for a user.
func (m *Positions) ResetPaperWallet(ctx context.Context, userID string) error {
	if userID == "" {
		return ErrUserIDRequired
	}

	return m.ensureStore().ResetPaperWallet(ctx, userID)
}

// UpdatePrice updates all open positions for a symbol with the latest price.
func (m *Positions) UpdatePrice(ctx context.Context, symbol string, price float64) error {
	if m == nil {
		return nil
	}

	// Store latest price for future ClosePosition calls (Gateway purification)
	m.priceMu.Lock()
	if m.latestPrices == nil {
		m.latestPrices = make(map[string]float64)
	}
	m.latestPrices[symbol] = price
	m.priceMu.Unlock()

	// Multi-Tenancy: Use empty string as userID to list open positions across all users for global price update.
	positions, err := m.ensureStore().ListOpenBySymbol(ctx, "", symbol)
	if err != nil {
		return fmt.Errorf("failed to list open positions for %s: %w", symbol, err)
	}

	for _, p := range positions {
		p.UpdatePnL(price)
		p.UpdatedAt = time.Now()

		// Notify Watchers (e.g., Risk Enforcer)
		for _, w := range m.watchers {
			w.OnPriceUpdate(ctx, p, price)
		}

		// Skip persistent Save on every tick to avoid N+1 DB writes.
		// Real-time P&L is broadcast to subscribers and recalculated on read if needed.

		m.broadcastMu.Lock()
		lastTime, exists := m.lastPriceBroadcast[p.ID]
		shouldBroadcast := !exists || time.Since(lastTime) >= 1*time.Second
		if shouldBroadcast {
			m.lastPriceBroadcast[p.ID] = time.Now()
		}
		m.broadcastMu.Unlock()

		if shouldBroadcast && m.publisher != nil {
			if err := m.publisher.PublishPositionEvent(ctx, p, EventTypeUpdated); err != nil {
				logError(ctx, "Failed to publish POSITION_UPDATED on price update", "error", err, "id", p.ID)
			}
		}
	}

	return nil
}

// Get retrieves a position by ID.
func (m *Positions) Get(ctx context.Context, userID, id string) (*Position, error) {
	return m.ensureStore().Get(ctx, userID, id)
}

// List retrieves all positions for a user.
func (m *Positions) List(ctx context.Context, userID string) ([]*Position, error) {
	return m.ensureStore().List(ctx, userID)
}

// ListOpen retrieves all open positions across all symbols.
func (m *Positions) ListOpen(ctx context.Context, userID string) ([]*Position, error) {
	return m.ensureStore().ListOpen(ctx, userID)
}

// ListOpenBySymbol retrieves all open positions for a specific symbol.
func (m *Positions) ListOpenBySymbol(ctx context.Context, userID, symbol string) ([]*Position, error) {
	return m.ensureStore().ListOpenBySymbol(ctx, userID, symbol)
}

// ListPositionsClosedSince retrieves all positions closed since a given timestamp.
func (m *Positions) ListPositionsClosedSince(ctx context.Context, userID string, since time.Time) ([]*Position, error) {
	return m.ensureStore().ListPositionsClosedSince(ctx, userID, since)
}

func validateStopLossMonotonicity(p *Position, newStop float64) error {
	if p.StopLoss <= 0 {
		return nil
	}

	if p.Side == PositionSideLong && newStop <= p.StopLoss {
		return fmt.Errorf("%w: for long position, new stop %.4f must be > current stop %.4f", ErrInvalidStopLoss, newStop, p.StopLoss)
	}

	if p.Side == PositionSideShort && newStop >= p.StopLoss {
		return fmt.Errorf("%w: for short position, new stop %.4f must be < current stop %.4f", ErrInvalidStopLoss, newStop, p.StopLoss)
	}

	return nil
}

// UpdateStopLoss updates position's stop loss ensuring non-widening risk monotonicity.
// A reason of "BREAKEVEN" marks the position as breakeven-protected.
func (m *Positions) UpdateStopLoss(ctx context.Context, userID, id string, newStop float64, reason string) (*Position, error) {
	if newStop <= 0 {
		return nil, fmt.Errorf("%w: stop loss must be greater than zero", ErrInvalidStopLoss)
	}

	store := m.ensureStore()
	p, err := store.Get(ctx, userID, id)
	if err != nil {
		return nil, fmt.Errorf("failed to get position %s: %w", id, err)
	}

	if p.Status == PositionStatusClosed {
		return nil, fmt.Errorf("%w: %s", ErrPositionClosed, id)
	}

	if err := validateStopLossMonotonicity(p, newStop); err != nil {
		return nil, err
	}

	p.StopLoss = newStop
	if reason == "BREAKEVEN" {
		p.IsBreakevenProtected = true
	}
	p.UpdatedAt = time.Now()

	err = store.WithTx(ctx, func(txCtx context.Context) error {
		if err := store.Save(txCtx, userID, p); err != nil {
			return fmt.Errorf("failed to save updated position stop loss: %w", err)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	if m.publisher != nil {
		if err := m.publisher.PublishPositionEvent(ctx, p, EventTypeUpdated); err != nil {
			logError(ctx, "Failed to publish POSITION_UPDATED on stop loss update", "error", err, "id", p.ID)
		}
	}

	return p, nil
}

type partialExitMetrics struct {
	fraction           float64
	partialEntryFee    float64
	partialExitFee     float64
	partialGrossPnL    float64
	partialRealizedPnL float64
}

func (m *Positions) calculatePartialExitMetrics(ctx context.Context, p *Position, closeQty, resolvedPrice, exitFeeRate float64) partialExitMetrics {
	fraction := closeQty / p.Quantity
	entryFee := p.EntryFee * fraction
	exitFee := (resolvedPrice * closeQty) * exitFeeRate

	var grossPnL float64
	if p.Side == PositionSideLong {
		grossPnL = (resolvedPrice - p.EntryPrice) * closeQty
	} else {
		grossPnL = (p.EntryPrice - resolvedPrice) * closeQty
	}

	return partialExitMetrics{
		fraction:           fraction,
		partialEntryFee:    entryFee,
		partialExitFee:     exitFee,
		partialGrossPnL:    grossPnL,
		partialRealizedPnL: grossPnL - (entryFee + exitFee),
	}
}

func (m *Positions) applyPartialCloseState(p *Position, closeQty, resolvedPrice float64, metrics partialExitMetrics) Position {
	p.Quantity -= closeQty
	p.Size = p.Quantity
	p.Notional = p.Quantity * p.EntryPrice
	if p.Margin > 0 {
		p.Margin *= (1.0 - metrics.fraction)
	}
	p.EntryFee -= metrics.partialEntryFee
	p.RealizedPnL += metrics.partialRealizedPnL
	p.UpdatePnL(resolvedPrice)
	p.UpdatedAt = time.Now()

	partialPos := *p
	partialPos.Status = PositionStatusClosed
	partialPos.Quantity = closeQty
	partialPos.Size = closeQty
	partialPos.CurrentPrice = resolvedPrice
	partialPos.GrossPnL = metrics.partialGrossPnL
	partialPos.EntryFee = metrics.partialEntryFee
	partialPos.ExitFee = metrics.partialExitFee
	partialPos.TotalFees = metrics.partialEntryFee + metrics.partialExitFee
	partialPos.RealizedPnL = metrics.partialRealizedPnL

	return partialPos
}

func (m *Positions) savePartialClose(ctx context.Context, userID string, p, partialPos *Position, reason string) error {
	store := m.ensureStore()

	return store.WithTx(ctx, func(txCtx context.Context) error {
		if err := store.Save(txCtx, userID, p); err != nil {
			return fmt.Errorf("failed to save partially closed position: %w", err)
		}

		return nil
	})
}

func (m *Positions) publishPositionUpdated(ctx context.Context, p *Position, logMsg string) {
	if m.publisher == nil {
		return
	}
	if err := m.publisher.PublishPositionEvent(ctx, p, EventTypeUpdated); err != nil {
		logError(ctx, logMsg, "error", err, "id", p.ID)
	}
}

// ClosePartialPosition partially closes an open position and records realized P&L for the closed fraction.
func (m *Positions) ClosePartialPosition(ctx context.Context, userID, id string, price, qty float64, reason string) (*Position, error) {
	if qty <= 0 {
		return nil, ErrInvalidQuantity
	}

	store := m.ensureStore()
	p, err := store.Get(ctx, userID, id)
	if err != nil {
		return nil, fmt.Errorf("failed to get position %s: %w", id, err)
	}

	if p.Status == PositionStatusClosed {
		return nil, fmt.Errorf("%w: %s", ErrPositionClosed, id)
	}

	if qty >= p.Quantity {
		closed, err := m.ClosePosition(ctx, userID, id, price, reason)
		if err != nil {
			return nil, err
		}

		return closed, nil
	}

	resolvedPrice := m.resolveClosePrice(ctx, p, price)
	exitFeeRate := m.resolveExitFeeRate(ctx, p, reason)
	metrics := m.calculatePartialExitMetrics(ctx, p, qty, resolvedPrice, exitFeeRate)
	partialPos := m.applyPartialCloseState(p, qty, resolvedPrice, metrics)
	partialPos.CloseReason = reason

	if err := m.savePartialClose(ctx, userID, p, &partialPos, reason); err != nil {
		return nil, err
	}

	m.publishPositionUpdated(ctx, p, "Failed to publish POSITION_UPDATED on partial close")

	return p, nil
}

// UpdatePosition updates a position's current price and P&L, then persists it.
func (m *Positions) UpdatePosition(ctx context.Context, p *Position) error {
	if p == nil {
		return ErrPositionNil
	}

	p.UpdatedAt = time.Now()

	if err := m.ensureStore().Save(ctx, p.UserID, p); err != nil {
		return fmt.Errorf("failed to save updated position %s: %w", p.ID, err)
	}

	if m.publisher != nil {
		if err := m.publisher.PublishPositionEvent(ctx, p, EventTypeUpdated); err != nil {
			logError(ctx, "Failed to publish POSITION_UPDATED", "error", err, "id", p.ID)
		}
	}

	return nil
}
