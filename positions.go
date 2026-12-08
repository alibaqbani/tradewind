package tradewind

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// PositionWatcher is notified of price updates for an open position; it is separate from PriceWatcher (interfaces.go), which subscribes to price ticks.
type PositionWatcher interface {
	OnPriceUpdate(ctx context.Context, p *Position, price float64)
}

// DefaultPriceSanityBand is the entry-price sanity band OpenPosition
// applies when no band was set with WithPriceSanityBand: an entry
// price more than 10% from the context market price is rejected.
const DefaultPriceSanityBand = 0.10

// Positions is safe for concurrent use; the zero value is not usable, use NewPositions.
type Positions struct {
	store         PositionStore
	bus           Bus
	journaler     Journaler
	settingsStore SettingsStore
	feeProvider   FeeProvider
	watchers      []PositionWatcher
	logger        Logger

	// allowStopWidening lifts the non-widening rule in
	// UpdateStopLoss; the bracket-sanity check still applies.
	allowStopWidening bool
	// priceSanityBand is the entry-price sanity band as a fraction
	// of the context price; 0 means DefaultPriceSanityBand.
	priceSanityBand float64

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

// NewPositions creates a new Positions manager. The bus and the
// journaler may both be nil: with a nil bus no position events
// are published, and with a nil journaler nothing is journaled.
// Positions are always tracked in memory regardless.
func NewPositions(store PositionStore, bus Bus, journaler Journaler, opts ...PositionsOption) *Positions {
	if store == nil || isNilStore(store) {
		store = NewMemPositionStore()
	}

	m := &Positions{
		store:              store,
		bus:                bus,
		journaler:          journaler,
		watchers:           make([]PositionWatcher, 0),
		latestPrices:       make(map[string]float64),
		lastPriceBroadcast: make(map[string]time.Time),
		rules:              make(map[string]MarketRules),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}

	return m
}

// PositionsOption is a functional option passed to NewPositions; a nil option is ignored.
type PositionsOption func(*Positions)

// WithPositionsLogger supplies the logger this manager writes to;
// without one it writes to the process-global logger installed with
// SetLogger, and with neither set it is silent.
func WithPositionsLogger(l Logger) PositionsOption {
	return func(m *Positions) {
		if l != nil {
			m.logger = l
		}
	}
}

// WithAllowStopWidening lifts the non-widening rule in UpdateStopLoss:
// a widened stop is accepted, so a host may give a trade room. The
// default is false (widening is rejected); the bracket-sanity check
// still applies either way, so a widened stop must stay on the
// correct side of entry.
func WithAllowStopWidening(allow bool) PositionsOption {
	return func(m *Positions) {
		m.allowStopWidening = allow
	}
}

// WithPriceSanityBand sets the entry-price sanity band OpenPosition
// applies, as a fraction of the context market price: 0.20 allows a
// 20% deviation. A negative band is ignored and keeps the current
// band, and 0 keeps the default; the default is
// DefaultPriceSanityBand (10%). Set a large band to allow volatile
// opens instead of disabling the check.
func WithPriceSanityBand(band float64) PositionsOption {
	return func(m *Positions) {
		if band >= 0 {
			m.priceSanityBand = band
		}
	}
}

// effectivePriceSanityBand returns the band OpenPosition applies: the
// band set with WithPriceSanityBand, or DefaultPriceSanityBand when
// none was set.
func (m *Positions) effectivePriceSanityBand() float64 {
	if m == nil || m.priceSanityBand == 0 {
		return DefaultPriceSanityBand
	}

	return m.priceSanityBand
}

// SetPrecisionRules stores rule under its normalised symbol, replacing any rule already held for that symbol; positions opened afterwards are clamped and validated against it.
func (m *Positions) SetPrecisionRules(rule MarketRules) {
	m.rulesMu.Lock()
	defer m.rulesMu.Unlock()
	if m.rules == nil {
		m.rules = make(map[string]MarketRules)
	}
	m.rules[normalizeSymbol(rule.Symbol)] = rule
}

// PrecisionRule returns the rules stored for symbol, looked up by its normalised form, and whether any were stored; without a rule the caller gets a zero MarketRules and false.
func (m *Positions) PrecisionRule(symbol string) (MarketRules, bool) {
	m.rulesMu.RLock()
	defer m.rulesMu.RUnlock()
	rule, exists := m.rules[normalizeSymbol(symbol)]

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
	// Round at the increment's own scale, so increments finer than
	// 1e-8 clamp correctly instead of collapsing to zero.
	if decimals := getDecimalPlaces(increment); decimals > 0 {
		scale := math.Pow10(decimals)
		res = math.Round(res*scale) / scale
	}

	return res
}

func (m *Positions) clampEntryAndQuantity(symbol string, rawEntryPrice, rawQuantity float64) (clampedPrice, clampedQty float64, err error) {
	rule, exists := m.PrecisionRule(symbol)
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

// SetFeeProvider installs the provider consulted for exchange fee rates after the user's settings have been checked; when neither yields a rate the fee is zero.
func (m *Positions) SetFeeProvider(fp FeeProvider) {
	m.feeProvider = fp
}

// AddWatcher appends w to the watchers notified on every price update for an open position; there is no matching remove, so a watcher stays registered for the life of the manager.
func (m *Positions) AddWatcher(w PositionWatcher) {
	m.watchers = append(m.watchers, w)
}

func validatePriceSanity(contextPrice, entryPrice, band float64) error {
	if contextPrice > 0 && entryPrice > 0 {
		if math.Abs(entryPrice-contextPrice)/contextPrice > band {
			return fmt.Errorf("%w: entry price %.4f deviates >%.0f%% from context market price %.4f",
				ErrPriceDeviation, entryPrice, band*100, contextPrice)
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
// The side must be LONG or SHORT, and the quantity must be positive after
// the notional fallback (a zero or negative quantity, including one a
// precision rule clamps to zero, is rejected with ErrQuantityPositive).
func (m *Positions) OpenPosition(ctx context.Context, params OpenPositionParams) (*Position, error) {
	if params.Side != PositionSideLong && params.Side != PositionSideShort {
		return nil, fmt.Errorf("%w: %q", ErrInvalidPositionSide, params.Side)
	}

	rawEntryPrice := params.EntryPrice
	rawQuantity := params.Quantity
	if rawQuantity <= 0 && rawEntryPrice > 0 {
		rawQuantity = params.Notional / rawEntryPrice
	}

	entryPrice, quantity, err := m.clampEntryAndQuantity(params.Symbol, rawEntryPrice, rawQuantity)
	if err != nil {
		return nil, err
	}

	if quantity <= 0 {
		return nil, ErrQuantityPositive
	}

	if err := validatePriceSanity(params.ContextPrice, entryPrice, m.effectivePriceSanityBand()); err != nil {
		return nil, err
	}

	p := m.buildPositionFromParams(ctx, params, entryPrice, quantity, params.Notional)

	if err := validateBracketSanity(p.Side, p.EntryPrice, p.StopLoss, p.TakeProfit); err != nil {
		return nil, err
	}

	if err := m.saveNewPosition(ctx, params, p); err != nil {
		return nil, err
	}

	if m.bus != nil {
		if err := m.bus.PublishPositionEvent(ctx, p, EventTypeOpened); err != nil {
			logErrorTo(m.logger, ctx, "Failed to publish POSITION_OPENED", "error", err, "id", p.ID)
		}
	}
	logActivityTo(m.logger, ctx, "EXECUTION", "INFO", fmt.Sprintf("Opened %s position for %s at %.4f", p.Side, p.Symbol, p.EntryPrice), p.Symbol, map[string]any{"notional": p.Notional, "quantity": p.Quantity})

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
	// Settings saved for the user are authoritative, even at zero: a
	// host that sets both rates to 0 runs fee-free on purpose.
	if isMaker {
		return set.MakerFeeRate, true
	}
	return set.TakerFeeRate, true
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

// resolveFeeRate resolves the fee rate for one order: the user's
// settings first, then the fee provider, then the documented default
// maker/taker rates. Only a passive limit order earns the maker rate;
// every other order type pays the taker rate.
func (m *Positions) resolveFeeRate(ctx context.Context, userID, exchange, symbol string, orderType OrderType) float64 {
	isMaker := orderType == OrderTypeLimitPassive

	if rate, ok := m.resolveFeeFromSettings(ctx, userID, isMaker); ok {
		return rate
	}
	if rate, ok := m.resolveFeeFromProvider(ctx, userID, exchange, symbol, isMaker); ok {
		return rate
	}

	// No store or provider: the documented default fee table, not a
	// silent zero. A position opened without a settings store still
	// pays the default maker/taker rate.
	if isMaker {
		return DefaultMakerFeeRate
	}
	return DefaultTakerFeeRate
}

// isTakeProfitReason reports whether a close reason names a
// take-profit exit. The spelling is forgiving: "take-profit",
// "take_profit" and "TAKE_PROFIT" (and any case mix) all count, because
// a host naturally writes the reason the way the README does; only the
// exact constant used to pay maker before.
func isTakeProfitReason(reason string) bool {
	normalised := strings.ReplaceAll(strings.ToLower(reason), "-", "_")

	return normalised == "take_profit"
}

func (m *Positions) resolveExitFeeRate(ctx context.Context, p *Position, reason string) float64 {
	exitOrderType := OrderTypeMarketableLimit
	if isTakeProfitReason(reason) {
		exitOrderType = OrderTypeLimitPassive
	}

	rate := m.resolveFeeRate(ctx, p.UserID, p.Exchange, p.Symbol, exitOrderType)
	if rate == 0 && p.FeeRate > 0 {
		return p.FeeRate
	}

	return rate
}

// ClosePosition marks a position as closed and calculates realized P&L.
// The close price is moved adversely by the user's Slippage before P&L
// is calculated: a long exit fills below the given price, a short exit
// above it. A Slippage of 0 in settings means the 0.001 default, not no
// slippage — the same zero-means-default rule the engine and the
// enforcer use.
// Realized P&L accumulates across partial closes, so the returned
// position holds the trade's total realised P&L, not just the last
// fraction's. The stored closed record carries only this close's
// fraction, so listings of closed positions sum without double-counting
// the earlier legs.
func (m *Positions) ClosePosition(ctx context.Context, userID, id string, price float64, reason string) (*Position, error) {
	store := m.ensureStore()
	p, err := m.Get(ctx, userID, id)
	if err != nil {
		return nil, fmt.Errorf("failed to get position %s: %w", id, err)
	}

	if p.Status == PositionStatusClosed {
		return nil, fmt.Errorf("%w: %s", ErrPositionClosed, id)
	}

	price = m.resolveClosePrice(ctx, p, price)
	m.updateClosedPositionFields(ctx, p, price, reason)

	// The record carries only this close's fraction: GrossPnL and
	// TotalFees already describe the final fraction, so the record's
	// realised P&L is their difference. The position itself keeps the
	// accumulated total for the caller.
	record := *p
	record.RealizedPnL = p.GrossPnL - p.TotalFees

	err = store.WithTx(ctx, func(txCtx context.Context) error {
		if err := store.Save(txCtx, userID, &record); err != nil {
			return fmt.Errorf("failed to save closed position: %w", err)
		}

		if m.journaler != nil {
			if err := m.journaler.LogEntry(txCtx, p); err != nil {
				return fmt.Errorf("failed to log trade exit in journal: %w", err)
			}
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	// Publish Event AFTER successful transaction
	if m.bus != nil {
		if err := m.bus.PublishPositionEvent(ctx, p, EventTypeClosed); err != nil {
			logErrorTo(m.logger, ctx, "Failed to publish POSITION_CLOSED", "error", err, "id", p.ID)
		}
	}
	logActivityTo(m.logger, ctx, "EXECUTION", "INFO", fmt.Sprintf("Closed %s position for %s (Reason: %s)", p.Side, p.Symbol, reason), p.Symbol, map[string]any{"realized_pnl": p.RealizedPnL, "close_price": p.CurrentPrice})

	return p, nil
}

func (m *Positions) resolveClosePrice(ctx context.Context, p *Position, price float64) float64 {
	resolvedPrice := price
	if resolvedPrice == 0 {
		m.priceMu.RLock()
		lp, ok := m.latestPrices[normalizeSymbol(p.Symbol)]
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
	// Paper-only library: slippage always applies. A Slippage of 0 in
	// settings means the default, not no slippage.
	slippage := 0.001
	if m.settingsStore != nil {
		if set, err := m.settingsStore.GetSettings(ctx, p.UserID); err == nil && set != nil && set.Slippage > 0 {
			slippage = set.Slippage
		}
	}

	if slippage <= 0 {
		return price
	}

	switch p.Side {
	case PositionSideLong:
		return price * (1 - slippage)
	case PositionSideShort:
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

	// RealizedPnL accumulates across closes: a partial close already
	// recorded its share in RealizedPnL, so this close adds only its
	// own fraction's net P&L. GrossPnL and TotalFees describe this
	// final fraction only; RealizedPnL is the trade total. ClosePosition
	// saves a copy whose RealizedPnL is only this fraction's net P&L,
	// so the stored record does not repeat the earlier legs.
	p.RealizedPnL += p.GrossPnL - p.TotalFees
	p.UnrealizedPnL = 0
}

// ResetPaperWallet deletes all of the user's positions through the store's PaperWalletResetter capability; a store without it returns ErrPaperWalletResetUnsupported, and an empty userID returns ErrUserIDRequired.
func (m *Positions) ResetPaperWallet(ctx context.Context, userID string) error {
	if userID == "" {
		return ErrUserIDRequired
	}

	resetter, ok := m.ensureStore().(PaperWalletResetter)
	if !ok {
		return ErrPaperWalletResetUnsupported
	}

	return resetter.ResetPaperWallet(ctx, userID)
}

// UpdatePrice records price as the latest for symbol, refreshes unrealised P&L on the in-memory copies of every open position, and notifies watchers and subscribers at most once per second per position;
// it never persists the per-tick P&L, so a later Get still shows open-time P&L. It is a no-op on a nil receiver.
func (m *Positions) UpdatePrice(ctx context.Context, symbol string, price float64) error {
	if m == nil {
		return nil
	}

	// Keep the latest price so a close without an explicit price can use it.
	m.priceMu.Lock()
	if m.latestPrices == nil {
		m.latestPrices = make(map[string]float64)
	}
	m.latestPrices[normalizeSymbol(symbol)] = price
	m.priceMu.Unlock()

	// Multi-Tenancy: Use empty string as userID to list open positions across all users for global price update.
	positions, err := m.ensureStore().ListOpenBySymbol(ctx, "", symbol)
	if err != nil {
		return fmt.Errorf("failed to list open positions for %s: %w", symbol, err)
	}

	for _, p := range positions {
		p.UpdatePnL(price)
		p.UpdatedAt = time.Now()

		for _, w := range m.watchers {
			w.OnPriceUpdate(ctx, p, price)
		}

		// Skip the store Save on every tick.
		// Real-time P&L is broadcast to subscribers and recalculated on read if needed.

		m.broadcastMu.Lock()
		lastTime, exists := m.lastPriceBroadcast[p.ID]
		shouldBroadcast := !exists || time.Since(lastTime) >= 1*time.Second
		if shouldBroadcast {
			m.lastPriceBroadcast[p.ID] = time.Now()
		}
		m.broadcastMu.Unlock()

		if shouldBroadcast && m.bus != nil {
			if err := m.bus.PublishPositionEvent(ctx, p, EventTypeUpdated); err != nil {
				logErrorTo(m.logger, ctx, "Failed to publish POSITION_UPDATED on price update", "error", err, "id", p.ID)
			}
		}
	}

	return nil
}

// Get returns the position with the given ID from the configured store, or an error when it is not found; userID is passed through to the store.
func (m *Positions) Get(ctx context.Context, userID, id string) (*Position, error) {
	p, err := m.ensureStore().Get(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	normalizeQuantity(p)

	return p, nil
}

// List returns every position the configured store holds for userID, open and closed.
func (m *Positions) List(ctx context.Context, userID string) ([]*Position, error) {
	list, err := m.ensureStore().List(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, p := range list {
		normalizeQuantity(p)
	}

	return list, nil
}

// ListOpen returns only the user's positions that are still open, across all symbols.
func (m *Positions) ListOpen(ctx context.Context, userID string) ([]*Position, error) {
	list, err := m.ensureStore().ListOpen(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, p := range list {
		normalizeQuantity(p)
	}

	return list, nil
}

// ListOpenBySymbol returns only the user's open positions for symbol, matching either spelling of the symbol.
func (m *Positions) ListOpenBySymbol(ctx context.Context, userID, symbol string) ([]*Position, error) {
	list, err := m.ensureStore().ListOpenBySymbol(ctx, userID, normalizeSymbol(symbol))
	if err != nil {
		return nil, err
	}
	for _, p := range list {
		normalizeQuantity(p)
	}

	return list, nil
}

// ListPositionsClosedSince returns the user's positions closed at or after since; an empty userID returns positions for all users.
func (m *Positions) ListPositionsClosedSince(ctx context.Context, userID string, since time.Time) ([]*Position, error) {
	list, err := m.ensureStore().ListPositionsClosedSince(ctx, userID, since)
	if err != nil {
		return nil, err
	}
	for _, p := range list {
		normalizeQuantity(p)
	}

	return list, nil
}

func (m *Positions) validateStopLossMonotonicity(p *Position, newStop float64) error {
	if p.StopLoss <= 0 || m.allowStopWidening {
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

// UpdateStopLoss updates position's stop loss ensuring non-widening risk monotonicity, unless the manager was built with
// WithAllowStopWidening: widening is then accepted, so a host may give a trade room.
// The new stop must also sit on the correct side of entry, except for
// the enforcer's breakeven and trailing stops, which sit on the far
// side by design.
// A reason of "BREAKEVEN" marks the position as breakeven-protected.
func (m *Positions) UpdateStopLoss(ctx context.Context, userID, id string, newStop float64, reason string) (*Position, error) {
	if newStop <= 0 {
		return nil, fmt.Errorf("%w: stop loss must be greater than zero", ErrInvalidStopLoss)
	}

	store := m.ensureStore()
	p, err := m.Get(ctx, userID, id)
	if err != nil {
		return nil, fmt.Errorf("failed to get position %s: %w", id, err)
	}

	if p.Status == PositionStatusClosed {
		return nil, fmt.Errorf("%w: %s", ErrPositionClosed, id)
	}

	if err := m.validateStopLossMonotonicity(p, newStop); err != nil {
		return nil, err
	}

	// The new stop must sit on the correct side of entry: a long stop
	// above entry (or a short stop below it) would never trigger, so
	// the position would lose its protection silently. The enforcer's
	// own protective stops are the exception: a breakeven stop sits
	// above entry for a long (below for a short) by design, and so does
	// a trailing stop on a profitable trade; both are recognised by the
	// enforcer as valid.
	if reason != "BREAKEVEN" && reason != "TRAILING_STOP" {
		if err := validateBracketSanity(p.Side, p.EntryPrice, newStop, p.TakeProfit); err != nil {
			return nil, err
		}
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

	if m.bus != nil {
		if err := m.bus.PublishPositionEvent(ctx, p, EventTypeUpdated); err != nil {
			logErrorTo(m.logger, ctx, "Failed to publish POSITION_UPDATED on stop loss update", "error", err, "id", p.ID)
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
	partialPos.ID = uuid.NewString() // New ID: the store keys by ID, and the original still belongs to the open remainder.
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

func (m *Positions) savePartialClose(ctx context.Context, userID string, p, partialPos *Position) error {
	store := m.ensureStore()

	return store.WithTx(ctx, func(txCtx context.Context) error {
		if err := store.Save(txCtx, userID, p); err != nil {
			return fmt.Errorf("failed to save partially closed position: %w", err)
		}
		if err := store.Save(txCtx, userID, partialPos); err != nil {
			return fmt.Errorf("failed to save closed leg of partial close: %w", err)
		}

		// The closed leg is the lifecycle entry: the remainder stays open.
		if m.journaler != nil {
			if err := m.journaler.LogEntry(txCtx, partialPos); err != nil {
				return fmt.Errorf("failed to log partial close in journal: %w", err)
			}
		}

		return nil
	})
}

func (m *Positions) publishPositionUpdated(ctx context.Context, p *Position, logMsg string) {
	if m.bus == nil {
		return
	}
	if err := m.bus.PublishPositionEvent(ctx, p, EventTypeUpdated); err != nil {
		logErrorTo(m.logger, ctx, logMsg, "error", err, "id", p.ID)
	}
}

// ClosePartialPosition partially closes an open position and records realized P&L for the closed fraction.
func (m *Positions) ClosePartialPosition(ctx context.Context, userID, id string, price, qty float64, reason string) (*Position, error) {
	if qty <= 0 {
		return nil, ErrInvalidQuantity
	}

	p, err := m.Get(ctx, userID, id)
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

	if err := m.savePartialClose(ctx, userID, p, &partialPos); err != nil {
		return nil, err
	}

	m.publishPositionUpdated(ctx, p, "Failed to publish POSITION_UPDATED on partial close")

	// The closed leg is a closed position in its own right, so it gets a CLOSED event alongside the remainder's UPDATED event.
	if m.bus != nil {
		if err := m.bus.PublishPositionEvent(ctx, &partialPos, EventTypeClosed); err != nil {
			logErrorTo(m.logger, ctx, "Failed to publish POSITION_CLOSED on partial close", "error", err, "id", partialPos.ID)
		}
	}

	return p, nil
}

// UpdatePosition updates a position's current price and P&L, then persists it.
// An inverted bracket is rejected, not stored: a long whose stop is
// above entry or take-profit below entry (and the mirror for a short)
// would never liquidate on that bracket. A breakeven-protected
// position is the exception: its stop sits above entry for a long
// (below for a short) by design, so only its take-profit is checked.
func (m *Positions) UpdatePosition(ctx context.Context, p *Position) error {
	if p == nil {
		return ErrPositionNil
	}

	stop := p.StopLoss
	if p.IsBreakevenProtected {
		stop = 0
	}
	if err := validateBracketSanity(p.Side, p.EntryPrice, stop, p.TakeProfit); err != nil {
		return err
	}

	p.UpdatedAt = time.Now()

	if err := m.ensureStore().Save(ctx, p.UserID, p); err != nil {
		return fmt.Errorf("failed to save updated position %s: %w", p.ID, err)
	}

	if m.bus != nil {
		if err := m.bus.PublishPositionEvent(ctx, p, EventTypeUpdated); err != nil {
			logErrorTo(m.logger, ctx, "Failed to publish POSITION_UPDATED", "error", err, "id", p.ID)
		}
	}

	return nil
}
