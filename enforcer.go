package tradewind

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"
)

// RiskEnforcer is safe for concurrent use. The zero value is not usable; use NewRiskEnforcer.
type RiskEnforcer struct {
	posManager    EnforcerPositionManager
	bus           EnforcerBus
	settingsStore SettingsStore
	feeProvider   FeeProvider
	logger        Logger
	cache         sync.Map // userID:posID -> *Position
	prices        map[string]float64
	pricesMu      sync.RWMutex
	liquidating   sync.Map // userID:posID -> bool
	trailingStops sync.Map // userID:posID -> bool
	posMu         sync.Mutex
	wg            sync.WaitGroup

	tickInterval       time.Duration
	liquidationTimeout time.Duration
}

// EnforcerOption configures a RiskEnforcer; a nil option is ignored.
type EnforcerOption func(*RiskEnforcer)

// WithTickInterval sets how often Start re-checks cached positions; a non-positive duration keeps the 1s default.
func WithTickInterval(d time.Duration) EnforcerOption {
	return func(re *RiskEnforcer) {
		if d > 0 {
			re.tickInterval = d
		}
	}
}

// WithLiquidationTimeout sets how long a triggered liquidation may run before its context times out; a non-positive duration keeps the 10s default.
func WithLiquidationTimeout(d time.Duration) EnforcerOption {
	return func(re *RiskEnforcer) {
		if d > 0 {
			re.liquidationTimeout = d
		}
	}
}

// WithEnforcerLogger supplies the logger the enforcer writes to;
// without one it writes to the process-global logger installed with
// SetLogger, and with neither set it is silent. A nil logger is
// ignored.
func WithEnforcerLogger(l Logger) EnforcerOption {
	return func(re *RiskEnforcer) {
		if l != nil {
			re.logger = l
		}
	}
}

// NewRiskEnforcer wires a RiskEnforcer to pm for position reads and bus for position events, without validating either; Start is what first uses the position manager.
func NewRiskEnforcer(pm EnforcerPositionManager, bus EnforcerBus, opts ...EnforcerOption) *RiskEnforcer {
	re := &RiskEnforcer{
		posManager:         pm,
		bus:                bus,
		prices:             make(map[string]float64),
		tickInterval:       1 * time.Second,
		liquidationTimeout: 10 * time.Second,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(re)
		}
	}

	return re
}

// SetSettingsStore sets the user settings store for protection parameters.
func (re *RiskEnforcer) SetSettingsStore(s SettingsStore) {
	re.settingsStore = s
}

// SetFeeProvider sets the exchange fee provider for breakeven calculations.
func (re *RiskEnforcer) SetFeeProvider(fp FeeProvider) {
	re.feeProvider = fp
}

// positionKey is the enforcer's per-user position key: position IDs are only unique per user, so trailing-stop and liquidation state key on userID:posID.
func positionKey(userID, posID string) string {
	return userID + ":" + posID
}

// priceKey is the enforcer's per-exchange price key: the same symbol trades on different exchanges at different prices.
func priceKey(exchange, symbol string) string {
	return exchange + ":" + normalizeSymbol(symbol)
}

func (re *RiskEnforcer) isTrailingStopActive(key string) bool {
	val, ok := re.trailingStops.Load(key)
	if !ok {
		return false
	}
	active, _ := val.(bool)

	return active
}

func (re *RiskEnforcer) markTrailingStopActive(key string) {
	re.trailingStops.Store(key, true)
}

// OnPriceUpdate is called by the position manager on every tick for each open position.
func (re *RiskEnforcer) OnPriceUpdate(ctx context.Context, p *Position, price float64) {
	if price <= 0 || p == nil {
		return
	}
	re.updatePrice(p.Exchange, p.Symbol, price)

	re.posMu.Lock()
	p.UpdateExtremes(price)
	p.UpdatePnL(price)
	re.posMu.Unlock()

	re.checkPositionProtection(ctx, p)

	re.posMu.Lock()
	shouldLiq, reason := re.evaluateLiquidation(ctx, p, price)
	re.posMu.Unlock()

	if shouldLiq {
		re.triggerLiquidation(ctx, p, price, reason)
	}
}

type protectionParams struct {
	autoBEEnabled          bool
	autoBETriggerPct       float64
	trailingStopEnabled    bool
	trailingStopTriggerPct float64
	trailingStopATRMult    float64
	slippage               float64
	makerFee               float64
	takerFee               float64
}

// getProtectionParams resolves the protection parameters for one position from its defaults, then the user's settings, then the fee provider.
// Start calls it once per cached position per tick, so the settings store and fee provider are hit that often: both must be cheap and side-effect-free.
func (re *RiskEnforcer) getProtectionParams(ctx context.Context, p *Position) protectionParams {
	params := protectionParams{
		autoBEEnabled:          true,
		autoBETriggerPct:       0.0030, // same as NewDefaultSettings
		trailingStopEnabled:    false,
		trailingStopTriggerPct: 0.0060,
		trailingStopATRMult:    1.50,
		slippage:               0.001,
		makerFee:               DefaultMakerFeeRate,
		takerFee:               DefaultTakerFeeRate,
	}

	if re.settingsStore != nil {
		if set, err := re.settingsStore.GetSettings(ctx, p.UserID); err == nil && set != nil {
			params.autoBEEnabled = set.AutoBreakevenEnabled
			params.autoBETriggerPct = set.AutoBreakevenTriggerPct
			params.trailingStopEnabled = set.TrailingStopEnabled
			params.trailingStopTriggerPct = set.TrailingStopTriggerPct
			params.trailingStopATRMult = set.TrailingStopATRMultiplier
			if set.Slippage > 0 {
				params.slippage = set.Slippage
			}
			params.makerFee = set.MakerFeeRate
			params.takerFee = set.TakerFeeRate
		}
	}

	if re.feeProvider != nil {
		if rates, err := re.feeProvider.GetFeeRates(ctx, p.UserID, p.Exchange, p.Symbol); err == nil {
			params.makerFee = rates.Maker
			params.takerFee = rates.Taker
		}
	}

	return params
}

func (re *RiskEnforcer) checkPositionProtection(ctx context.Context, p *Position) {
	if p == nil || p.Status != PositionStatusOpen {
		return
	}

	params := re.getProtectionParams(ctx, p)
	re.evaluateBreakevenProtection(ctx, p, params)
	re.evaluateTrailingStopProtection(ctx, p, params)
}

func (re *RiskEnforcer) evaluateBreakevenProtection(ctx context.Context, p *Position, params protectionParams) {
	re.posMu.Lock()
	pnlFraction := p.UnrealizedPnLPct / 100.0
	currentSL := p.StopLoss
	isBEProtected := p.IsBreakevenProtected
	side := p.Side

	if !params.autoBEEnabled || isBEProtected || pnlFraction < params.autoBETriggerPct {
		re.posMu.Unlock()

		return
	}

	beStop := p.CalculateBreakevenStop(params.makerFee, params.takerFee, params.slippage)
	shouldUpdateBE := (side == PositionSideLong && (currentSL == 0 || beStop > currentSL)) ||
		(side == PositionSideShort && (currentSL == 0 || beStop < currentSL))

	re.posMu.Unlock()

	if !shouldUpdateBE {
		return
	}

	if _, err := re.posManager.UpdateStopLoss(ctx, p.UserID, p.ID, beStop, "BREAKEVEN"); err == nil {
		re.posMu.Lock()
		p.StopLoss = beStop
		p.IsBreakevenProtected = true
		re.posMu.Unlock()
		logActivityTo(re.logger, ctx, "EXECUTION", "INFO", fmt.Sprintf("Breakeven stop loss activated for %s", p.Symbol), p.Symbol, map[string]any{"stop_price": beStop})
	} else {
		logErrorTo(re.logger, ctx, "RiskEnforcer: failed to update breakeven stop loss", "error", err, "id", p.ID)
	}
}

// resolveTrailingStopATRMult returns the configured static trailing-stop ATR multiplier.
func resolveTrailingStopATRMult(params protectionParams) float64 {
	return params.trailingStopATRMult
}

func (re *RiskEnforcer) evaluateTrailingStopProtection(ctx context.Context, p *Position, params protectionParams) {
	re.posMu.Lock()
	pnlFraction := p.UnrealizedPnLPct / 100.0
	currentSL := p.StopLoss
	highestPrice := p.HighestPrice
	lowestPrice := p.LowestPrice
	entryPrice := p.EntryPrice
	side := p.Side

	if !params.trailingStopEnabled || pnlFraction < params.trailingStopTriggerPct {
		re.posMu.Unlock()

		return
	}

	volBuffer := math.Max(p.RealizedVol, 0.010) * entryPrice
	atrMult := resolveTrailingStopATRMult(params)
	atrDist := atrMult * volBuffer

	var trailingStop float64
	if side == PositionSideLong {
		trailingStop = highestPrice - atrDist
	} else {
		trailingStop = lowestPrice + atrDist
	}

	shouldUpdateTrailing := (side == PositionSideLong && trailingStop > currentSL) ||
		(side == PositionSideShort && (currentSL == 0 || trailingStop < currentSL))

	re.posMu.Unlock()

	if !shouldUpdateTrailing {
		return
	}

	if _, err := re.posManager.UpdateStopLoss(ctx, p.UserID, p.ID, trailingStop, "TRAILING_STOP"); err == nil {
		re.posMu.Lock()
		p.StopLoss = trailingStop
		re.markTrailingStopActive(positionKey(p.UserID, p.ID))
		re.posMu.Unlock()
		logActivityTo(re.logger, ctx, "EXECUTION", "INFO", fmt.Sprintf("Trailing stop updated for %s", p.Symbol), p.Symbol, map[string]any{"stop_price": trailingStop})
	} else {
		logErrorTo(re.logger, ctx, "RiskEnforcer: failed to update trailing stop loss", "error", err, "id", p.ID)
	}
}

func (re *RiskEnforcer) updatePrice(exchange, symbol string, price float64) {
	re.pricesMu.Lock()
	defer re.pricesMu.Unlock()
	re.prices[priceKey(exchange, symbol)] = price
}

func (re *RiskEnforcer) getPrice(exchange, symbol string) (float64, bool) {
	re.pricesMu.RLock()
	defer re.pricesMu.RUnlock()
	price, ok := re.prices[priceKey(exchange, symbol)]

	return price, ok
}

// Start loads every open position into the enforcement cache, subscribes to position events when a bus is set, then re-checks cached positions every tickInterval (default 1s) until ctx ends, when it waits for pending liquidations and returns ctx.Err();
// initialisation failures are only logged, never returned.
// Each tick hits the settings store and the fee provider once per cached position (see getProtectionParams), so both must be cheap and side-effect-free.
func (re *RiskEnforcer) Start(ctx context.Context) error {
	logInfoTo(re.logger, ctx, "Risk Enforcer Started")

	// 1. Initialize cache from the position manager
	// Multi-Tenancy: Use empty string to list all positions across all users for global enforcement.
	positions, err := re.posManager.ListOpen(ctx, "")
	if err != nil {
		logErrorTo(re.logger, ctx, "RiskEnforcer: failed to initialize cache", "error", err)
	} else {
		for _, p := range positions {
			re.cache.Store(positionKey(p.UserID, p.ID), p)
		}
		logInfoTo(re.logger, ctx, "Risk Enforcer Cache Initialized", "count", len(positions))
	}

	// 2. Subscribe to Position Events to keep cache in sync
	if re.bus != nil {
		unsubscribe, err := re.bus.SubscribePositionEvents(ctx, re.handlePositionEvent)
		if err != nil {
			logErrorTo(re.logger, ctx, "RiskEnforcer: failed to subscribe to position events", "error", err)
		} else if unsubscribe != nil {
			defer unsubscribe()
		}
	}

	ticker := time.NewTicker(re.tickInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			logInfoTo(re.logger, ctx, "Risk Enforcer Stopping, waiting for pending liquidations...")
			re.wg.Wait()

			return ctx.Err()
		case <-ticker.C:
			re.checkPositions(ctx)
		}
	}
}

func (re *RiskEnforcer) handlePositionEvent(ctx context.Context, evt *PositionEvent) {
	if evt.Pos == nil {
		return
	}

	key := positionKey(evt.Pos.UserID, evt.Pos.ID)

	switch evt.Type {
	case EventTypeOpened, EventTypeUpdated:
		if evt.Pos.Status == PositionStatusOpen {
			re.cache.Store(key, evt.Pos)
		} else {
			re.cache.Delete(key)
			re.trailingStops.Delete(key)
		}
	case EventTypeClosed:
		re.cache.Delete(key)
		re.trailingStops.Delete(key)
	}
}

func (re *RiskEnforcer) checkPositions(ctx context.Context) {
	re.cache.Range(func(key, value interface{}) bool {
		p := value.(*Position)
		price, ok := re.getPrice(p.Exchange, p.Symbol)
		if !ok {
			return true
		}

		re.posMu.Lock()
		p.UpdateExtremes(price)
		p.UpdatePnL(price)
		re.posMu.Unlock()

		re.checkPositionProtection(ctx, p)

		re.posMu.Lock()
		shouldLiq, reason := re.evaluateLiquidation(ctx, p, price)
		re.posMu.Unlock()

		if shouldLiq {
			re.triggerLiquidation(ctx, p, price, reason)
		}

		return true
	})
}

func (re *RiskEnforcer) triggerLiquidation(ctx context.Context, p *Position, price float64, reason string) {
	key := positionKey(p.UserID, p.ID)
	if _, loaded := re.liquidating.LoadOrStore(key, true); loaded {
		return
	}

	re.posMu.Lock()
	sym := p.Symbol
	posID := p.ID
	userID := p.UserID
	sl := p.StopLoss
	tp := p.TakeProfit
	re.posMu.Unlock()

	re.wg.Add(1)
	logWarnTo(re.logger, ctx, "RiskEnforcer: Triggering automated liquidation",
		"symbol", sym, "id", posID, "user", userID, "price", price, "sl", sl, "tp", tp, "reason", reason)
	logActivityTo(re.logger, ctx, "EXECUTION", "RISK", fmt.Sprintf("Automated exit triggered for %s: %s", sym, reason), sym, map[string]any{"price": price, "id": posID})

	go func(key, posID string, uID string, closePrice float64, exitReason string) {
		defer re.wg.Done()
		defer re.liquidating.Delete(key)

		// Create a separate context for liquidation to ensure it completes even if parent is canceled
		liqCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), re.liquidationTimeout)
		defer cancel()

		if _, err := re.posManager.ClosePosition(liqCtx, uID, posID, closePrice, exitReason); err != nil {
			logErrorTo(re.logger, ctx, "RiskEnforcer: failed to close position", "error", err, "id", posID, "user", uID)
		}
	}(key, posID, userID, price, reason)
}

func (re *RiskEnforcer) evaluateLiquidation(ctx context.Context, p *Position, currentPrice float64) (shouldLiquidate bool, reason string) {
	if currentPrice <= 0 || p == nil {
		return false, ""
	}

	if re.isStopValid(ctx, p) && isStopTriggered(p, currentPrice) {
		return true, re.resolveStopLossReason(positionKey(p.UserID, p.ID), p.IsBreakevenProtected)
	}

	if re.isProfitValid(ctx, p) && isProfitTriggered(p, currentPrice) {
		return true, "TAKE_PROFIT"
	}

	return false, ""
}

func (re *RiskEnforcer) isStopValid(ctx context.Context, p *Position) bool {
	if p.StopLoss <= 0 {
		return false
	}

	if p.Side == PositionSideLong {
		if p.IsBreakevenProtected || re.isTrailingStopActive(positionKey(p.UserID, p.ID)) || p.StopLoss < p.EntryPrice {
			return true
		}
		logWarnTo(re.logger, ctx, "RiskEnforcer: Inverted StopLoss bracket detected",
			"id", p.ID, "symbol", p.Symbol, "side", p.Side, "entry", p.EntryPrice, "stop_loss", p.StopLoss)

		return false
	}

	if p.Side == PositionSideShort {
		if p.IsBreakevenProtected || re.isTrailingStopActive(positionKey(p.UserID, p.ID)) || p.StopLoss > p.EntryPrice {
			return true
		}
		logWarnTo(re.logger, ctx, "RiskEnforcer: Inverted StopLoss bracket detected",
			"id", p.ID, "symbol", p.Symbol, "side", p.Side, "entry", p.EntryPrice, "stop_loss", p.StopLoss)

		return false
	}

	return false
}

func isStopTriggered(p *Position, currentPrice float64) bool {
	if p.Side == PositionSideLong {
		return currentPrice <= p.StopLoss
	}
	if p.Side == PositionSideShort {
		return currentPrice >= p.StopLoss
	}

	return false
}

func (re *RiskEnforcer) isProfitValid(ctx context.Context, p *Position) bool {
	if p.TakeProfit <= 0 {
		return false
	}

	if p.Side == PositionSideLong {
		if p.TakeProfit > p.EntryPrice {
			return true
		}
		logWarnTo(re.logger, ctx, "RiskEnforcer: Inverted TakeProfit bracket detected",
			"id", p.ID, "symbol", p.Symbol, "side", p.Side, "entry", p.EntryPrice, "take_profit", p.TakeProfit)

		return false
	}

	if p.Side == PositionSideShort {
		if p.TakeProfit < p.EntryPrice {
			return true
		}
		logWarnTo(re.logger, ctx, "RiskEnforcer: Inverted TakeProfit bracket detected",
			"id", p.ID, "symbol", p.Symbol, "side", p.Side, "entry", p.EntryPrice, "take_profit", p.TakeProfit)

		return false
	}

	return false
}

func isProfitTriggered(p *Position, currentPrice float64) bool {
	if p.Side == PositionSideLong {
		return currentPrice >= p.TakeProfit
	}
	if p.Side == PositionSideShort {
		return currentPrice <= p.TakeProfit
	}

	return false
}

func (re *RiskEnforcer) resolveStopLossReason(key string, isBEProtected bool) string {
	if re.isTrailingStopActive(key) {
		return "TRAILING_STOP_LOSS"
	}
	if isBEProtected {
		return "STOP_LOSS_BREAKEVEN"
	}

	return "STOP_LOSS"
}
