package tradewind

import "strings"

// normalizeSymbol returns the canonical form of a symbol: uppercase with
// every "/", "-", "_" and whitespace character removed, so "BTC/USDT",
// "BTC-USDT", "btcusdt" and "BTC USDT" are one symbol everywhere. Every
// subsystem keys books, rules, queue levels, positions and price maps by
// this form; stored records keep the spelling the host passed in.
func normalizeSymbol(symbol string) string {
	s := strings.ToUpper(symbol)
	s = strings.ReplaceAll(s, "/", "")
	s = strings.ReplaceAll(s, "-", "")
	s = strings.ReplaceAll(s, "_", "")
	s = strings.Join(strings.Fields(s), "")

	return s
}
