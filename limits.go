package papertrade

// Limits are the account-level guardrails the settings validator checks
// against. They are plain values; the library does not fetch them from
// anywhere. Hosts that persist limits can implement their own store.
type Limits struct {
	MaxActiveSymbols     int
	MaxRiskLimitPct      float64
	MaxDailyLossPct      float64
	MaxOpenPositions     int
	MaxConsecutiveLosses int
}

// NewDefaultLimits returns the default guardrails.
func NewDefaultLimits() Limits {
	return Limits{
		MaxActiveSymbols:     5,
		MaxRiskLimitPct:      5.0,
		MaxDailyLossPct:      10.0,
		MaxOpenPositions:     20,
		MaxConsecutiveLosses: 10,
	}
}
