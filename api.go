package papertrade

import (
	"github.com/alibaqbani/papertrade/engine"
	"github.com/alibaqbani/papertrade/execution"
	"github.com/alibaqbani/papertrade/positions"
	"github.com/alibaqbani/papertrade/risk"
	"github.com/alibaqbani/papertrade/types"
)

// ApplyImpact calculates the temporary and permanent price impact using default configuration.
var ApplyImpact = engine.ApplyImpact

// Bus publishes order and position events to the host application.
type Bus = types.Bus

// CachedSettingsStore implements SettingsStore with an in-memory cache.
type CachedSettingsStore = types.CachedSettingsStore

// CalculateFundingPayment calculates the funding payment collateral change for a position.
// Payment = PositionSize * MarkPrice * FundingRate
// Returns positive float if position receives funding, negative if position pays funding.
var CalculateFundingPayment = engine.CalculateFundingPayment

// CalculateMarkPrice calculates fair mark price based on index price, funding rate, and settlement time remaining.
// Formula: MarkPrice = IndexPrice * (1 + FundingRate * (T_settle / 8h))
var CalculateMarkPrice = engine.CalculateMarkPrice

// CalculateMarkPriceWithRatio calculates fair mark price using a direct T_settle / 8h ratio.
var CalculateMarkPriceWithRatio = engine.CalculateMarkPriceWithRatio

// CalculateStreakRiskMultiplier returns the risk scale ratio for consecutive losses.
var CalculateStreakRiskMultiplier = risk.CalculateStreakRiskMultiplier

// CircuitBreaker tracks P&L and consecutive losses to trigger trading halts.
type CircuitBreaker = risk.CircuitBreaker

// CorrelationGroup represents a group of correlated assets.
type CorrelationGroup = risk.CorrelationGroup

// CorrelationTracker calculates exposure across correlated asset groups.
type CorrelationTracker = risk.CorrelationTracker

// DefaultClearancePenaltyRate is the 1.5% penalty applied during liquidation.
const DefaultClearancePenaltyRate = engine.DefaultClearancePenaltyRate

// DefaultCorrelationGroups defines common asset correlations.
var DefaultCorrelationGroups = risk.DefaultCorrelationGroups

// DefaultFundingInterval is the standard 8-hour funding settlement window.
const DefaultFundingInterval = engine.DefaultFundingInterval

// DefaultImpactConfig provides default market impact configuration.
var DefaultImpactConfig = engine.DefaultImpactConfig

// DefaultInitialFunds is the starting paper balance (USD) when no
// settings are available.
const DefaultInitialFunds = types.DefaultInitialFunds

// DefaultMakerFeeRate and DefaultTakerFeeRate are the single fee table
// used by the engine, the enforcer and the default settings: maker
// 0.02%, taker 0.05%.
const DefaultMakerFeeRate = types.DefaultMakerFeeRate

// DefaultMarginTiers returns standard perpetual futures maintenance margin tiers.
var DefaultMarginTiers = engine.DefaultMarginTiers

type DefaultSizer = risk.DefaultSizer

// DefaultMakerFeeRate and DefaultTakerFeeRate are the single fee table
// used by the engine, the enforcer and the default settings: maker
// 0.02%, taker 0.05%.
const DefaultTakerFeeRate = types.DefaultTakerFeeRate

// Depth is a snapshot of an order book at one moment.
type Depth = types.Depth

// Direction constants for Setup.Direction.
const DirectionLong = types.DirectionLong

// Direction constants for Setup.Direction.
const DirectionShort = types.DirectionShort

// EnforcerBus subscribes to position events. The returned function
// unsubscribes; the error reports a subscription failure.
type EnforcerBus = types.EnforcerBus

// EnforcerPositionManager is the position surface the risk enforcer needs.
type EnforcerPositionManager = types.EnforcerPositionManager

// EngineFillEvent represents an order fill event emitted by PaperMatchingEngine.
type EngineFillEvent = engine.EngineFillEvent

// EngineOption configures a MarginEngine instance.
type EngineOption = engine.EngineOption

var ErrAdapterNotFound = types.ErrAdapterNotFound

// ErrBufferClosed is returned when submitting operations to a closed LatencyBuffer.
var ErrBufferClosed = engine.ErrBufferClosed

var ErrConvictionTooLow = risk.ErrConvictionTooLow

// ErrCrossedBook is returned when an updated depth results in BestBid >= BestAsk.
var ErrCrossedBook = engine.ErrCrossedBook

// Standard paper matching engine error definitions.
var ErrEngineClosed = engine.ErrEngineClosed

// ErrInsufficientFunds is returned by PlaceOrder when the order's
// notional, added to the notional already committed to open positions
// and open orders, would exceed the user's initial paper funds. It is
// a check only: no ledger is kept and no funds are reserved.
var ErrInsufficientFunds = types.ErrInsufficientFunds

// ErrInsufficientLiquidity is returned when the order book cannot satisfy a market order attempt.
var ErrInsufficientLiquidity = engine.ErrInsufficientLiquidity

var ErrInvalidBasePrice = engine.ErrInvalidBasePrice

// Errors returned when opening, closing or updating positions.
var ErrInvalidBracketPrices = types.ErrInvalidBracketPrices

var ErrInvalidConviction = risk.ErrInvalidConviction

// ErrInvalidDepth is returned when a nil depth snapshot or invalid depth structure is provided.
var ErrInvalidDepth = engine.ErrInvalidDepth

var ErrInvalidFundingRate = engine.ErrInvalidFundingRate

var ErrInvalidLossCount = risk.ErrInvalidLossCount

var ErrInvalidLotSize = engine.ErrInvalidLotSize

var ErrInvalidMargin = engine.ErrInvalidMargin

// Standard paper matching engine error definitions.
var ErrInvalidOrder = engine.ErrInvalidOrder

var ErrInvalidPrice = engine.ErrInvalidPrice

// Errors returned when opening, closing or updating positions.
var ErrInvalidQuantity = types.ErrInvalidQuantity

var ErrInvalidSize = engine.ErrInvalidSize

// Errors returned when opening, closing or updating positions.
var ErrInvalidStopLoss = types.ErrInvalidStopLoss

var ErrInvalidTickSize = engine.ErrInvalidTickSize

var ErrInvalidTiers = engine.ErrInvalidTiers

// Errors returned when opening, closing or updating positions.
var ErrMinNotionalUnmet = types.ErrMinNotionalUnmet

var ErrMissingRules = engine.ErrMissingRules

var ErrNilContext = risk.ErrNilContext

var ErrNilOrder = engine.ErrNilOrder

var ErrNilPosition = engine.ErrNilPosition

var ErrNilSetup = risk.ErrNilSetup

var ErrNotFound = types.ErrNotFound

// ErrOrderAlreadyCanceled is returned when trying to fill an order that has already been canceled.
var ErrOrderAlreadyCanceled = engine.ErrOrderAlreadyCanceled

// ErrOrderAlreadyFilled is returned when a cancel request arrives after an order has already filled.
var ErrOrderAlreadyFilled = engine.ErrOrderAlreadyFilled

// Standard paper matching engine error definitions.
var ErrOrderFOKFailed = engine.ErrOrderFOKFailed

// ErrOrderNil is returned when a nil order is passed to PlaceOrder
// or Execute.
var ErrOrderNil = types.ErrOrderNil

var ErrOrderNotFound = types.ErrOrderNotFound

// Errors returned when opening, closing or updating positions.
var ErrPositionClosed = types.ErrPositionClosed

var ErrPositionIDEmpty = types.ErrPositionIDEmpty

// Errors returned when opening, closing or updating positions.
var ErrPositionNil = types.ErrPositionNil

var ErrPositionNotFound = types.ErrPositionNotFound

// Standard paper matching engine error definitions.
var ErrPostOnlyWouldCross = engine.ErrPostOnlyWouldCross

// Errors returned when opening, closing or updating positions.
var ErrPriceDeviation = types.ErrPriceDeviation

var ErrPricePositive = engine.ErrPricePositive

var ErrQuantityPositive = engine.ErrQuantityPositive

var ErrSymbolEmpty = risk.ErrSymbolEmpty

// ErrTradingHalted is returned when an order is placed while
// trading is halted.
var ErrTradingHalted = execution.ErrTradingHalted

// ErrUserIDEmpty is returned when a user ID is required but not provided.
var ErrUserIDEmpty = risk.ErrUserIDEmpty

// Errors returned when opening, closing or updating positions.
var ErrUserIDRequired = types.ErrUserIDRequired

// EventPublisher publishes risk and system-status events to the host.
type EventPublisher = types.EventPublisher

const EventTypeClosed = types.EventTypeClosed

const EventTypeOpened = types.EventTypeOpened

const EventTypeUpdated = types.EventTypeUpdated

// ExchangeProfile defines the normal distribution parameters (\mu, \sigma) for network latency.
type ExchangeProfile = engine.ExchangeProfile

// ExecutionAdapter executes paper orders against the simulated engine.
type ExecutionAdapter = types.ExecutionAdapter

// ExecutionRegistry manages multiple ExecutionAdapter instances keyed by trading mode.
type ExecutionRegistry = types.ExecutionRegistry

// ExecutionService is an ExecutionAdapter that can receive settings
// updates.
type ExecutionService = types.ExecutionService

// FeeProvider resolves maker/taker fee rates for a user.
type FeeProvider = types.FeeProvider

// FeeRates carries maker/taker fee rates for a user on an exchange/symbol.
type FeeRates = types.FeeRates

// FeeType represents the role in execution (Maker vs Taker).
type FeeType = engine.FeeType

const FeeTypeMaker = engine.FeeTypeMaker

const FeeTypeTaker = engine.FeeTypeTaker

// FillEvent represents a fill execution event triggered by market trades.
type FillEvent = engine.FillEvent

// FillHandler defines a callback function for fill events.
type FillHandler = engine.FillHandler

// GetLatencyProfile returns the exchange profile for the specified exchange.
var GetLatencyProfile = engine.GetLatencyProfile

// ImpactConfig holds configurable coefficients for Almgren-Chriss market impact calculations.
type ImpactConfig = engine.ImpactConfig

// Journaler records position lifecycle entries. Implementations are
// host-provided; the library ships none.
type Journaler = types.Journaler

// KillSwitch handles technical trading halts based on latency and connectivity.
type KillSwitch = risk.KillSwitch

// LatencyBuffer manages submitted orders and cancellation requests with stochastic network latency
// and resolves race conditions between order fills and cancellations.
type LatencyBuffer = engine.LatencyBuffer

// LatencyConfig configures a LatencyBuffer instance.
type LatencyConfig = engine.LatencyConfig

// Level is one price level of an order book.
type Level = types.Level

// Limits are the account-level guardrails the settings validator checks
// against. They are plain values; the library does not fetch them from
// anywhere. Hosts that persist limits can implement their own store.
type Limits = types.Limits

// LiquidationStatus contains position margin and liquidation evaluation metrics.
type LiquidationStatus = engine.LiquidationStatus

// Logger is the logging interface the library writes to. The host
// supplies an implementation with SetLogger; with none set the library
// is silent. Activity is a structured audit-style entry.
type Logger = types.Logger

// MarginEngine calculates mark prices, tiered maintenance margin, liquidation statuses, and funding payments.
type MarginEngine = engine.MarginEngine

// MarginPosition represents a perpetual futures position evaluated by the margin engine.
type MarginPosition = engine.MarginPosition

// MarginTier represents a maintenance margin tier based on position notional value.
type MarginTier = engine.MarginTier

// MarketRules defines exchange precision and lot constraints for a symbol.
type MarketRules = types.MarketRules

// MemOrderStore is an in-memory, thread-safe OrderStore. It stores
// copies of orders so callers cannot mutate stored state through a
// returned pointer, and returns copies for the same reason. Orders are
// keyed by order ID; listings filter by the order's UserID. A lookup
// with an empty userID matches an order of any user, which is how the
// adapter looks orders up by ID alone.
type MemOrderStore = types.MemOrderStore

// MemPositionStore implements an in-memory, thread-safe store for positions.
// It returns copies of positions to prevent external modifications from affecting the store state.
type MemPositionStore = types.MemPositionStore

// MemSettingsStore is an in-memory SettingsStore. State is lost on
// restart; hosts that need durability implement SettingsStore
// themselves.
type MemSettingsStore = types.MemSettingsStore

// NewCachedSettingsStore creates a new CachedSettingsStore.
var NewCachedSettingsStore = types.NewCachedSettingsStore

// NewCircuitBreaker creates a new CircuitBreaker.
var NewCircuitBreaker = risk.NewCircuitBreaker

// NewCorrelationTracker creates a new CorrelationTracker.
var NewCorrelationTracker = risk.NewCorrelationTracker

// NewDefaultImpactConfig creates an ImpactConfig populated with standard defaults.
var NewDefaultImpactConfig = engine.NewDefaultImpactConfig

// NewDefaultLimits returns the default guardrails.
var NewDefaultLimits = types.NewDefaultLimits

// NewDefaultSettings returns a Settings struct with reasonable default values.
// The user ID is optional: the origin took it as a required argument, but
// the shared sizer calls NewDefaultSettings() with no arguments, so the
// parameter is variadic and both call forms compile.
var NewDefaultSettings = types.NewDefaultSettings

var NewDefaultSizer = risk.NewDefaultSizer

// NewExecutionRegistry creates a new ExecutionRegistry.
var NewExecutionRegistry = types.NewExecutionRegistry

// NewKillSwitch creates a new technical KillSwitch.
var NewKillSwitch = risk.NewKillSwitch

// NewLatencyBuffer creates and starts a new LatencyBuffer.
var NewLatencyBuffer = engine.NewLatencyBuffer

// NewMarginEngine creates a new MarginEngine with default or customized settings.
var NewMarginEngine = engine.NewMarginEngine

// NewMarketRules creates a MarketRules value for a symbol.
var NewMarketRules = types.NewMarketRules

// NewMemOrderStore creates a new MemOrderStore.
var NewMemOrderStore = types.NewMemOrderStore

// NewMemPositionStore creates a new MemPositionStore instance.
var NewMemPositionStore = types.NewMemPositionStore

// NewMemSettingsStore creates an empty in-memory settings store.
var NewMemSettingsStore = types.NewMemSettingsStore

// NewOrderBook initializes and returns a new OrderBook instance.
var NewOrderBook = engine.NewOrderBook

// NewPaperMatchingEngine creates and initializes a PaperMatchingEngine instance.
var NewPaperMatchingEngine = engine.NewPaperMatchingEngine

// NewPositions creates a new Positions manager.
var NewPositions = positions.NewPositions

// NewPrecisionValidator creates a PrecisionValidator with optional initial symbol rules.
var NewPrecisionValidator = engine.NewPrecisionValidator

// NewQueueTracker creates a new thread-safe QueueTracker instance.
var NewQueueTracker = engine.NewQueueTracker

// NewRisk creates a new Risk manager with the given stores and publisher.
var NewRisk = risk.NewRisk

// NewRiskEnforcer creates a new RiskEnforcer.
var NewRiskEnforcer = execution.NewRiskEnforcer

// NewShadowRecoveryEngine creates a new ShadowRecoveryEngine instance.
var NewShadowRecoveryEngine = risk.NewShadowRecoveryEngine

// NewSimulatedAdapter creates a new SimulatedAdapter. It returns an
// error (not a nil-wired adapter) when posService or riskManager is
// nil; bus and settingsStore are optional and may be nil.
var NewSimulatedAdapter = execution.NewSimulatedAdapter

// NewThrottler creates a new Throttler instance.
var NewThrottler = risk.NewThrottler

// NextFundingBoundary returns the next 8-hour UTC boundary (00:00, 08:00, 16:00 UTC) strictly after t.
var NextFundingBoundary = engine.NextFundingBoundary

// OpenPositionParams describes a new position to open, order-based.
// There is no setup-based entry point in the library.
type OpenPositionParams = types.OpenPositionParams

// Option defines a functional option for configuring SimulatedAdapter.
type Option = execution.Option

// Order is a single paper order.
type Order = types.Order

// OrderBook maintains a thread-safe L2 order book with sorted bids and asks.
type OrderBook = engine.OrderBook

// OrderEvent describes a lifecycle transition of an order.
type OrderEvent = types.OrderEvent

const OrderEventTypeCancelled = types.OrderEventTypeCancelled

const OrderEventTypeFilled = types.OrderEventTypeFilled

const OrderEventTypePlaced = types.OrderEventTypePlaced

const OrderEventTypeRejected = types.OrderEventTypeRejected

// OrderStatus is the lifecycle state of an order.
type OrderStatus = types.OrderStatus

const OrderStatusCancelled = types.OrderStatusCancelled

const OrderStatusFilled = types.OrderStatusFilled

const OrderStatusNew = types.OrderStatusNew

const OrderStatusPartiallyFilled = types.OrderStatusPartiallyFilled

const OrderStatusRejected = types.OrderStatusRejected

// OrderStore persists orders.
type OrderStore = types.OrderStore

// OrderType is the type of an order. v1 supports market and limit orders
// only; stop orders are not part of the library.
type OrderType = types.OrderType

const OrderTypeLimit = types.OrderTypeLimit

// OrderTypeLimitPassive marks a limit order expected to rest in the
// book (maker). Used for fee resolution.
const OrderTypeLimitPassive = types.OrderTypeLimitPassive

const OrderTypeMarket = types.OrderTypeMarket

// OrderTypeMarketableLimit marks a limit order expected to cross the
// spread (taker). Used for fee resolution.
const OrderTypeMarketableLimit = types.OrderTypeMarketableLimit

// PaperEngineConfig configures the PaperMatchingEngine instance.
type PaperEngineConfig = engine.PaperEngineConfig

// PaperMatchingEngine coordinates market primitives (OrderBook, QueueTracker, LatencyBuffer, ImpactEngine, MarginEngine).
type PaperMatchingEngine = engine.PaperMatchingEngine

// Position represents an open or closed trading position.
type Position = types.Position

// PositionCloseRequest asks the host to close a position, for example
// when a risk limit is breached.
type PositionCloseRequest = types.PositionCloseRequest

// PositionEvent describes a lifecycle transition of a position.
type PositionEvent = types.PositionEvent

// PositionService is the interface the simulated adapter uses to manage
// positions. It is implemented by *Positions.
type PositionService = types.PositionService

// PositionSide is the direction of a position: long or short.
type PositionSide = types.PositionSide

const PositionSideLong = types.PositionSideLong

const PositionSideShort = types.PositionSideShort

// PositionStatus is the lifecycle state of a position.
type PositionStatus = types.PositionStatus

// PositionStatusClosed represents a closed position.
const PositionStatusClosed = types.PositionStatusClosed

// PositionStatusOpen represents an active position.
const PositionStatusOpen = types.PositionStatusOpen

// PositionStore persists positions.
type PositionStore = types.PositionStore

// PositionWatcher is notified of price updates for an open position, for
// example by the risk enforcer. It is separate from PriceWatcher
// (interfaces.go), which subscribes to price ticks.
type PositionWatcher = positions.PositionWatcher

// Positions handles opening and closing of positions.
type Positions = positions.Positions

// PrecisionValidator manages rules per symbol and validates/formats orders.
type PrecisionValidator = engine.PrecisionValidator

// PriceWatcher subscribes to price ticks for a symbol. Implementations
// are host-provided; the library ships none.
type PriceWatcher = types.PriceWatcher

// ProcessFunding evaluates whether an 8-hour funding boundary has elapsed since last funding time,
// updates the position collateral with funding payment/receipt, and returns the net payment.
var ProcessFunding = engine.ProcessFunding

// Pre-defined exchange profiles.
var ProfileBinance = engine.ProfileBinance

// Pre-defined exchange profiles.
var ProfileCoinEx = engine.ProfileCoinEx

// Publisher defines the interface for position-related event broadcasting.
type Publisher = positions.Publisher

// QueueTracker tracks FIFO queue position and quote pulling for passive limit orders.
type QueueTracker = engine.QueueTracker

// Risk handles risk-related checks for trading operations.
type Risk = risk.Risk

// RiskEnforcer monitors open positions and enforces Stop-Loss and Take-Profit thresholds.
type RiskEnforcer = execution.RiskEnforcer

// RiskEvent is a single risk-limit event published to the host.
type RiskEvent = types.RiskEvent

type RiskProfilePreset = types.RiskProfilePreset

const RiskProfilePresetAggressive = types.RiskProfilePresetAggressive

const RiskProfilePresetConservative = types.RiskProfilePresetConservative

const RiskProfilePresetCustom = types.RiskProfilePresetCustom

const RiskProfilePresetModerate = types.RiskProfilePresetModerate

// Constants for risk states.
const RiskStatusNormal = risk.RiskStatusNormal

// Constants for risk states.
const RiskStatusShadowVerification = risk.RiskStatusShadowVerification

// RoundPrice rounds a price to the nearest tick_size increment using scaled integer / decimal precision.
var RoundPrice = engine.RoundPrice

// RoundQuantity rounds a quantity to the nearest step_size increment using scaled integer / decimal precision.
var RoundQuantity = engine.RoundQuantity

// SetLogger installs the logger used by the library. Passing nil
// restores silent (no-op) logging.
var SetLogger = types.SetLogger

// Settings represents the user-specific preferences and risk limits.
type Settings = types.Settings

// SettingsStore persists per-user settings.
type SettingsStore = types.SettingsStore

// Setup is the minimal description of a trading setup that the risk
// manager can size. It is deliberately small: identity, symbol,
// direction, entry zone, stop, targets and the market context above.
// The library never executes a setup and never derives a signal from
// one; ExecuteSetup lives in the host application (Nonstop), not here.
type Setup = types.Setup

// SetupContext carries the market context recorded with a setup: the
// price and volatility figures the caller observed when the setup was
// formed. It contains no strategy logic and no signal; it is data the
// caller passes in.
type SetupContext = types.SetupContext

// ShadowRecoveryEngine manages geometric streak throttling and shadow regime recovery.
type ShadowRecoveryEngine = risk.ShadowRecoveryEngine

// Side is the direction of an order: buy or sell.
type Side = types.Side

const SideBuy = types.SideBuy

const SideSell = types.SideSell

// SimulatedAdapter implements a high-fidelity simulated execution
// environment using PaperMatchingEngine. It is paper-only: it never
// places a real order on any exchange.
type SimulatedAdapter = execution.SimulatedAdapter

// Sizer computes a position size in USD for a setup. The library ships
// one implementation, DefaultSizer (volatility-scaled sizing); hosts can
// plug in their own formula, for example a Kelly-style sizer, without
// changing the risk manager.
type Sizer = types.Sizer

// SystemStatusEvent reports a trading halt or resume.
type SystemStatusEvent = types.SystemStatusEvent

// Throttler handles behavioral-based trading adjustments.
type Throttler = risk.Throttler

// TimeInForce controls how long an order stays active.
type TimeInForce = types.TimeInForce

const TimeInForceFOK = types.TimeInForceFOK

const TimeInForceGTC = types.TimeInForceGTC

const TimeInForceIOC = types.TimeInForceIOC

const TimeInForcePostOnly = types.TimeInForcePostOnly

// TrackedOrder represents an active passive limit order being tracked in the FIFO queue.
type TrackedOrder = engine.TrackedOrder

// Trade is one executed trade observed on a market feed.
type Trade = types.Trade

// TradingModePaper is the only trading mode this library supports.
const TradingModePaper = types.TradingModePaper

// TruncatePrice truncates/floors a price to the tick_size increment using scaled integer / decimal precision.
var TruncatePrice = engine.TruncatePrice

// TruncateQuantity truncates/floors a quantity to the step_size increment using scaled integer / decimal precision.
var TruncateQuantity = engine.TruncateQuantity

// ValidateNotional verifies that price * quantity >= minNotional.
var ValidateNotional = engine.ValidateNotional

// ValidatePrice verifies that price is aligned with tick_size.
var ValidatePrice = engine.ValidatePrice

// ValidateQuantity verifies that quantity is aligned with step_size.
var ValidateQuantity = engine.ValidateQuantity

// ValidationError represents a collection of validation violations.
type ValidationError = types.ValidationError

// WithClearancePenaltyRate overrides the default liquidation clearance penalty rate.
var WithClearancePenaltyRate = engine.WithClearancePenaltyRate

// WithMarginTiers overrides the default margin tiers.
var WithMarginTiers = engine.WithMarginTiers

// WithPaperEngine supplies a custom PaperMatchingEngine instance.
var WithPaperEngine = execution.WithPaperEngine

// WithPaperEngineConfig supplies a PaperEngineConfig to build a
// PaperMatchingEngine instance.
var WithPaperEngineConfig = execution.WithPaperEngineConfig
