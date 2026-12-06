package execution

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/alibaqbani/papertrade/types"
)

// RiskEnforcer monitors open positions and enforces Stop-Loss and Take-Profit thresholds.
// It is safe for concurrent use.
type RiskEnforcer struct {
	posManager    types.EnforcerPositionManager
	bus           types.EnforcerBus
	settingsStore types.SettingsStore
	feeProvider   types.FeeProvider
	cache         sync.Map // userID:posID -> *Position
	prices        map[string]float64
	pricesMu      sync.RWMutex
	liquidating   sync.Map
	trailingStops sync.Map // posID -> bool
	posMu         sync.Mutex
	wg            sync.WaitGroup
}

// NewRiskEnforcer creates a new RiskEnforcer.
func NewRiskEnforcer(pm types.EnforcerPositionManager, bus types.EnforcerBus) *RiskEnforcer {
	return &RiskEnforcer{
		posManager: pm,
		bus:        bus,
		prices:     make(map[string]float64),
	}
}

// SetSettingsStore sets the user settings store for protection parameters.
func (re *RiskEnforcer) SetSettingsStore(s types.SettingsStore) {
	re.settingsStore = s
}

// SetFeeProvider sets the exchange fee provider for breakeven calculations.
func (re *RiskEnforcer) SetFeeProvider(fp types.FeeProvider) {
	re.feeProvider = fp
}

func (re *RiskEnforcer) isTrailingStopActive(posID string) bool {
	val, ok := re.trailingStops.Load(posID)
	if !ok {
		return false
	}
	active, _ := val.(bool)

	return active
}

func (re *RiskEnforcer) markTrailingStopActive(posID string) {
	re.trailingStops.Store(posID, true)
}

// OnPriceUpdate is called by the position manager on every tick for each open position.
func (re *RiskEnforcer) OnPriceUpdate(ctx context.Context, p *types.Position, price float64) {
	if price <= 0 || p == nil {
		return
	}
	re.updatePrice(p.Symbol, price)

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

func (re *RiskEnforcer) getProtectionParams(ctx context.Context, p *types.Position) protectionParams {
	params := protectionParams{
		autoBEEnabled:          true,
		autoBETriggerPct:       0.0120, // 1.20% buffer
		trailingStopEnabled:    false,
		trailingStopTriggerPct: 0.0060,
		trailingStopATRMult:    1.50,
		slippage:               0.001,
		makerFee:               0.0002,
		takerFee:               0.0005,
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

func (re *RiskEnforcer) checkPositionProtection(ctx context.Context, p *types.Position) {
	if p == nil || p.Status != types.PositionStatusOpen {
		return
	}

	params := re.getProtectionParams(ctx, p)
	re.evaluateBreakevenProtection(ctx, p, params)
	re.evaluateTrailingStopProtection(ctx, p, params)
}

func (re *RiskEnforcer) evaluateBreakevenProtection(ctx context.Context, p *types.Position, params protectionParams) {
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
	shouldUpdateBE := (side == types.PositionSideLong && (currentSL == 0 || beStop > currentSL)) ||
		(side == types.PositionSideShort && (currentSL == 0 || beStop < currentSL))

	re.posMu.Unlock()

	if !shouldUpdateBE {
		return
	}

	if _, err := re.posManager.UpdateStopLoss(ctx, p.UserID, p.ID, beStop, "BREAKEVEN"); err == nil {
		re.posMu.Lock()
		p.StopLoss = beStop
		p.IsBreakevenProtected = true
		re.posMu.Unlock()
		types.LogActivity(ctx, "EXECUTION", "INFO", fmt.Sprintf("Breakeven stop loss activated for %s", p.Symbol), p.Symbol, map[string]any{"stop_price": beStop})
	} else {
		types.LogError(ctx, "RiskEnforcer: failed to update breakeven stop loss", "error", err, "id", p.ID)
	}
}

// resolveTrailingStopATRMult returns the trailing-stop ATR multiplier.
// It is always the configured static multiplier.
func resolveTrailingStopATRMult(params protectionParams, hurst float64) float64 {
	return params.trailingStopATRMult
}

func (re *RiskEnforcer) evaluateTrailingStopProtection(ctx context.Context, p *types.Position, params protectionParams) {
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
	atrMult := resolveTrailingStopATRMult(params, p.Hurst)
	atrDist := atrMult * volBuffer

	var trailingStop float64
	if side == types.PositionSideLong {
		trailingStop = highestPrice - atrDist
	} else {
		trailingStop = lowestPrice + atrDist
	}

	shouldUpdateTrailing := (side == types.PositionSideLong && trailingStop > currentSL) ||
		(side == types.PositionSideShort && (currentSL == 0 || trailingStop < currentSL))

	re.posMu.Unlock()

	if !shouldUpdateTrailing {
		return
	}

	if _, err := re.posManager.UpdateStopLoss(ctx, p.UserID, p.ID, trailingStop, "TRAILING_STOP"); err == nil {
		re.posMu.Lock()
		p.StopLoss = trailingStop
		re.markTrailingStopActive(p.ID)
		re.posMu.Unlock()
		types.LogActivity(ctx, "EXECUTION", "INFO", fmt.Sprintf("Trailing stop updated for %s", p.Symbol), p.Symbol, map[string]any{"stop_price": trailingStop})
	} else {
		types.LogError(ctx, "RiskEnforcer: failed to update trailing stop loss", "error", err, "id", p.ID)
	}
}

func (re *RiskEnforcer) updatePrice(symbol string, price float64) {
	re.pricesMu.Lock()
	defer re.pricesMu.Unlock()
	re.prices[symbol] = price
}

func (re *RiskEnforcer) getPrice(symbol string) (float64, bool) {
	re.pricesMu.RLock()
	defer re.pricesMu.RUnlock()
	price, ok := re.prices[symbol]

	return price, ok
}

// Start runs the background monitoring loop.
func (re *RiskEnforcer) Start(ctx context.Context) error {
	types.LogInfo(ctx, "Risk Enforcer Started")

	// 1. Initialize Cache from DB
	// Multi-Tenancy: Use empty string to list all positions across all users for global enforcement.
	positions, err := re.posManager.ListOpen(ctx, "")
	if err != nil {
		types.LogError(ctx, "RiskEnforcer: failed to initialize cache", "error", err)
	} else {
		for _, p := range positions {
			key := fmt.Sprintf("%s:%s", p.UserID, p.ID)
			re.cache.Store(key, p)
		}
		types.LogInfo(ctx, "Risk Enforcer Cache Initialized", "count", len(positions))
	}

	// 2. Subscribe to Position Events to keep cache in sync
	if re.bus != nil {
		_, err := re.bus.SubscribePositionEvents(ctx, re.handlePositionEvent)
		if err != nil {
			types.LogError(ctx, "RiskEnforcer: failed to subscribe to position events", "error", err)
		}
	}

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			types.LogInfo(ctx, "Risk Enforcer Stopping, waiting for pending liquidations...")
			re.wg.Wait()

			return ctx.Err()
		case <-ticker.C:
			re.checkPositions(ctx)
		}
	}
}

func (re *RiskEnforcer) handlePositionEvent(ctx context.Context, evt *types.PositionEvent) {
	if evt.Pos == nil {
		return
	}

	key := fmt.Sprintf("%s:%s", evt.Pos.UserID, evt.Pos.ID)

	switch evt.Type {
	case types.EventTypeOpened, types.EventTypeUpdated:
		if evt.Pos.Status == types.PositionStatusOpen {
			re.cache.Store(key, evt.Pos)
		} else {
			re.cache.Delete(key)
			re.trailingStops.Delete(evt.Pos.ID)
		}
	case types.EventTypeClosed:
		re.cache.Delete(key)
		re.trailingStops.Delete(evt.Pos.ID)
	}
}

func (re *RiskEnforcer) checkPositions(ctx context.Context) {
	re.cache.Range(func(key, value interface{}) bool {
		p := value.(*types.Position)
		price, ok := re.getPrice(p.Symbol)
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

func (re *RiskEnforcer) triggerLiquidation(ctx context.Context, p *types.Position, price float64, reason string) {
	if _, loaded := re.liquidating.LoadOrStore(p.ID, true); loaded {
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
	types.LogWarn(ctx, "RiskEnforcer: Triggering automated liquidation",
		"symbol", sym, "id", posID, "user", userID, "price", price, "sl", sl, "tp", tp, "reason", reason)
	types.LogActivity(ctx, "EXECUTION", "RISK", fmt.Sprintf("Automated exit triggered for %s: %s", sym, reason), sym, map[string]any{"price": price, "id": posID})

	go func(posID string, uID string, closePrice float64, exitReason string) {
		defer re.wg.Done()
		defer re.liquidating.Delete(posID)

		// Create a separate context for liquidation to ensure it completes even if parent is canceled
		liqCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()

		if _, err := re.posManager.ClosePosition(liqCtx, uID, posID, closePrice, exitReason); err != nil {
			types.LogError(ctx, "RiskEnforcer: failed to close position", "error", err, "id", posID, "user", uID)
		}
	}(posID, userID, price, reason)
}

func (re *RiskEnforcer) evaluateLiquidation(ctx context.Context, p *types.Position, currentPrice float64) (shouldLiquidate bool, reason string) {
	if currentPrice <= 0 || p == nil {
		return false, ""
	}

	if re.isStopValid(ctx, p) && isStopTriggered(p, currentPrice) {
		return true, re.resolveStopLossReason(p.ID, p.IsBreakevenProtected)
	}

	if re.isProfitValid(ctx, p) && isProfitTriggered(p, currentPrice) {
		return true, "TAKE_PROFIT"
	}

	return false, ""
}

func (re *RiskEnforcer) isStopValid(ctx context.Context, p *types.Position) bool {
	if p.StopLoss <= 0 {
		return false
	}

	if p.Side == types.PositionSideLong {
		if p.IsBreakevenProtected || re.isTrailingStopActive(p.ID) || p.StopLoss < p.EntryPrice {
			return true
		}
		types.LogWarn(ctx, "RiskEnforcer: Inverted StopLoss bracket detected",
			"id", p.ID, "symbol", p.Symbol, "side", p.Side, "entry", p.EntryPrice, "stop_loss", p.StopLoss)

		return false
	}

	if p.Side == types.PositionSideShort {
		if p.IsBreakevenProtected || re.isTrailingStopActive(p.ID) || p.StopLoss > p.EntryPrice {
			return true
		}
		types.LogWarn(ctx, "RiskEnforcer: Inverted StopLoss bracket detected",
			"id", p.ID, "symbol", p.Symbol, "side", p.Side, "entry", p.EntryPrice, "stop_loss", p.StopLoss)

		return false
	}

	return false
}

func isStopTriggered(p *types.Position, currentPrice float64) bool {
	if p.Side == types.PositionSideLong {
		return currentPrice <= p.StopLoss
	}
	if p.Side == types.PositionSideShort {
		return currentPrice >= p.StopLoss
	}

	return false
}

func (re *RiskEnforcer) isProfitValid(ctx context.Context, p *types.Position) bool {
	if p.TakeProfit <= 0 {
		return false
	}

	if p.Side == types.PositionSideLong {
		if p.TakeProfit > p.EntryPrice {
			return true
		}
		types.LogWarn(ctx, "RiskEnforcer: Inverted TakeProfit bracket detected",
			"id", p.ID, "symbol", p.Symbol, "side", p.Side, "entry", p.EntryPrice, "take_profit", p.TakeProfit)

		return false
	}

	if p.Side == types.PositionSideShort {
		if p.TakeProfit < p.EntryPrice {
			return true
		}
		types.LogWarn(ctx, "RiskEnforcer: Inverted TakeProfit bracket detected",
			"id", p.ID, "symbol", p.Symbol, "side", p.Side, "entry", p.EntryPrice, "take_profit", p.TakeProfit)

		return false
	}

	return false
}

func isProfitTriggered(p *types.Position, currentPrice float64) bool {
	if p.Side == types.PositionSideLong {
		return currentPrice >= p.TakeProfit
	}
	if p.Side == types.PositionSideShort {
		return currentPrice <= p.TakeProfit
	}

	return false
}

func (re *RiskEnforcer) resolveStopLossReason(posID string, isBEProtected bool) string {
	if re.isTrailingStopActive(posID) {
		return "TRAILING_STOP_LOSS"
	}
	if isBEProtected {
		return "STOP_LOSS_BREAKEVEN"
	}

	return "STOP_LOSS"
}
