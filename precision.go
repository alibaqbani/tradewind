package tradewind

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
)

// Errors returned by precision validation.
var (
	ErrInvalidTickSize  = errors.New("invalid tick size: tick size must be positive")
	ErrInvalidLotSize   = errors.New("invalid step size: step size must be positive")
	ErrNilOrder         = errors.New("order cannot be nil")
	ErrMissingRules     = errors.New("missing market rules for symbol; register rules with SetPrecisionRules or NewPrecisionValidator")
	ErrPricePositive    = errors.New("price must be positive")
	ErrQuantityPositive = errors.New("quantity must be positive")
)

func getDecimalPlaces(v float64) int {
	if v <= 0 {
		return 0
	}
	str := strconv.FormatFloat(v, 'f', -1, 64)
	parts := strings.Split(str, ".")
	if len(parts) == 2 {
		return len(parts[1])
	}

	return 0
}

// RoundPrice rounds a price to the nearest tick_size increment using scaled integer / decimal precision.
func RoundPrice(price, tickSize float64) (float64, error) {
	if tickSize <= 0 {
		return 0, ErrInvalidTickSize
	}
	if price <= 0 {
		return 0, ErrPricePositive
	}
	decimals := getDecimalPlaces(tickSize)
	if decimals > 8 {
		decimals = 8
	}
	scale := math.Pow10(decimals)

	steps := math.Round(price / tickSize)
	result := steps * tickSize
	result = math.Round(result*scale) / scale
	result = math.Round(result*1e8) / 1e8

	return result, nil
}

// TruncatePrice truncates/floors a price to the tick_size increment using scaled integer / decimal precision.
func TruncatePrice(price, tickSize float64) (float64, error) {
	if tickSize <= 0 {
		return 0, ErrInvalidTickSize
	}
	if price <= 0 {
		return 0, ErrPricePositive
	}
	decimals := getDecimalPlaces(tickSize)
	if decimals > 8 {
		decimals = 8
	}
	scale := math.Pow10(decimals)

	steps := math.Floor(price/tickSize + 1e-12)
	result := steps * tickSize
	result = math.Round(result*scale) / scale
	result = math.Round(result*1e8) / 1e8

	return result, nil
}

// RoundQuantity rounds a quantity to the nearest step_size increment using scaled integer / decimal precision.
func RoundQuantity(qty, stepSize float64) (float64, error) {
	if stepSize <= 0 {
		return 0, ErrInvalidLotSize
	}
	if qty <= 0 {
		return 0, ErrQuantityPositive
	}
	decimals := getDecimalPlaces(stepSize)
	if decimals > 8 {
		decimals = 8
	}
	scale := math.Pow10(decimals)

	steps := math.Round(qty / stepSize)
	result := steps * stepSize
	result = math.Round(result*scale) / scale
	result = math.Round(result*1e8) / 1e8

	return result, nil
}

// TruncateQuantity truncates/floors a quantity to the step_size increment using scaled integer / decimal precision.
func TruncateQuantity(qty, stepSize float64) (float64, error) {
	if stepSize <= 0 {
		return 0, ErrInvalidLotSize
	}
	if qty <= 0 {
		return 0, ErrQuantityPositive
	}
	decimals := getDecimalPlaces(stepSize)
	if decimals > 8 {
		decimals = 8
	}
	scale := math.Pow10(decimals)

	steps := math.Floor(qty/stepSize + 1e-12)
	result := steps * stepSize
	result = math.Round(result*scale) / scale
	result = math.Round(result*1e8) / 1e8

	return result, nil
}

// ValidatePrice verifies that price is aligned with tick_size.
func ValidatePrice(price, tickSize float64) error {
	if tickSize <= 0 {
		return ErrInvalidTickSize
	}
	if price <= 0 {
		return ErrPricePositive
	}
	rounded, err := RoundPrice(price, tickSize)
	if err != nil {
		return err
	}
	if math.Abs(rounded-price) > 1e-9 {
		return ErrInvalidTickSize
	}

	return nil
}

// ValidateQuantity verifies that quantity is aligned with step_size.
func ValidateQuantity(qty, stepSize float64) error {
	if stepSize <= 0 {
		return ErrInvalidLotSize
	}
	if qty <= 0 {
		return ErrInvalidLotSize
	}
	truncated, err := TruncateQuantity(qty, stepSize)
	if err != nil {
		return err
	}
	if math.Abs(truncated-qty) > 1e-9 {
		return ErrInvalidLotSize
	}

	return nil
}

// ValidateNotional verifies that price * quantity >= minNotional.
func ValidateNotional(price, qty, minNotional float64) error {
	if minNotional <= 0 {
		return nil
	}
	notional := price * qty
	if notional < minNotional-1e-9 {
		return ErrMinNotionalUnmet
	}

	return nil
}

// canonicalizeSymbol strips special characters from a symbol string to form a canonical key.
func canonicalizeSymbol(symbol string) string {
	s := strings.ReplaceAll(symbol, "/", "")
	s = strings.ReplaceAll(s, "-", "")
	s = strings.ReplaceAll(s, "_", "")

	return s
}

// PrecisionValidator validates and formats orders against per-symbol rules; the zero value is not usable, use NewPrecisionValidator.
type PrecisionValidator struct {
	mu    sync.RWMutex
	rules map[string]MarketRules
}

// NewPrecisionValidator creates a PrecisionValidator with optional initial symbol rules.
func NewPrecisionValidator(rules ...MarketRules) *PrecisionValidator {
	pv := &PrecisionValidator{
		rules: make(map[string]MarketRules),
	}
	for _, r := range rules {
		pv.rules[r.Symbol] = r
		pv.rules[canonicalizeSymbol(r.Symbol)] = r
	}

	return pv
}

// SetRule stores rule under both its raw symbol and its separator-stripped canonical form, so later lookups match either spelling.
func (pv *PrecisionValidator) SetRule(rule MarketRules) {
	pv.mu.Lock()
	defer pv.mu.Unlock()
	pv.rules[rule.Symbol] = rule
	pv.rules[canonicalizeSymbol(rule.Symbol)] = rule
}

// Rule returns the rules for symbol, trying an exact match first and then the separator-stripped canonical form, with false when neither is stored.
func (pv *PrecisionValidator) Rule(symbol string) (MarketRules, bool) {
	pv.mu.RLock()
	defer pv.mu.RUnlock()

	r, ok := pv.rules[symbol]
	if ok {
		return r, true
	}

	r, ok = pv.rules[canonicalizeSymbol(symbol)]

	return r, ok
}

// ValidateOrder checks if an order adheres to market rules without modifying it.
func (pv *PrecisionValidator) ValidateOrder(order *Order, rules MarketRules) error {
	if order == nil {
		return ErrNilOrder
	}
	if err := pv.checkRulesExist(rules); err != nil {
		return err
	}
	if err := pv.validatePrices(order, rules); err != nil {
		return err
	}
	if err := pv.validateQuantity(order, rules); err != nil {
		return err
	}

	return pv.validateOrderNotional(order, rules)
}

func (pv *PrecisionValidator) checkRulesExist(rules MarketRules) error {
	if rules.TickSize <= 0 {
		return ErrInvalidTickSize
	}
	if rules.StepSize <= 0 {
		return ErrInvalidLotSize
	}

	return nil
}

func (pv *PrecisionValidator) validatePrices(order *Order, rules MarketRules) error {
	if order.Price > 0 {
		if err := ValidatePrice(order.Price, rules.TickSize); err != nil {
			return err
		}
	}
	return nil
}

func (pv *PrecisionValidator) validateQuantity(order *Order, rules MarketRules) error {
	if order.Quantity <= 0 {
		return ErrInvalidLotSize
	}
	if err := ValidateQuantity(order.Quantity, rules.StepSize); err != nil {
		return err
	}
	if rules.MinQty > 0 && order.Quantity < rules.MinQty-1e-9 {
		return ErrInvalidLotSize
	}
	if rules.MaxQty > 0 && order.Quantity > rules.MaxQty+1e-9 {
		return ErrInvalidLotSize
	}

	return nil
}

func (pv *PrecisionValidator) validateOrderNotional(order *Order, rules MarketRules) error {
	price := order.Price
	if price > 0 {
		return ValidateNotional(price, order.Quantity, rules.MinNotional)
	}

	return nil
}

// FormatOrder aligns order price to tick_size and quantity to step_size, then checks min notional.
func (pv *PrecisionValidator) FormatOrder(order *Order, rules MarketRules) (*Order, error) {
	if order == nil {
		return nil, ErrNilOrder
	}
	if err := pv.checkRulesExist(rules); err != nil {
		return nil, err
	}

	formatted := *order
	if err := pv.formatPrices(&formatted, rules); err != nil {
		return nil, err
	}
	if err := pv.formatQuantity(&formatted, rules); err != nil {
		return nil, err
	}
	if err := pv.validateOrderNotional(&formatted, rules); err != nil {
		return nil, err
	}

	return &formatted, nil
}

func (pv *PrecisionValidator) formatPrices(order *Order, rules MarketRules) error {
	if order.Price > 0 {
		roundedPrice, err := RoundPrice(order.Price, rules.TickSize)
		if err != nil {
			return err
		}
		order.Price = roundedPrice
	}
	return nil
}

func (pv *PrecisionValidator) formatQuantity(order *Order, rules MarketRules) error {
	if order.Quantity <= 0 {
		return ErrInvalidLotSize
	}
	truncatedQty, err := TruncateQuantity(order.Quantity, rules.StepSize)
	if err != nil {
		return err
	}
	if truncatedQty <= 0 {
		return ErrInvalidLotSize
	}
	order.Quantity = truncatedQty

	if rules.MinQty > 0 && order.Quantity < rules.MinQty-1e-9 {
		return ErrInvalidLotSize
	}
	if rules.MaxQty > 0 && order.Quantity > rules.MaxQty+1e-9 {
		return ErrInvalidLotSize
	}

	return nil
}

// ProcessOrder looks up rules for order.Symbol and formats/validates the order.
func (pv *PrecisionValidator) ProcessOrder(order *Order) (*Order, error) {
	if order == nil {
		return nil, ErrNilOrder
	}
	rule, ok := pv.Rule(order.Symbol)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrMissingRules, order.Symbol)
	}

	return pv.FormatOrder(order, rule)
}
