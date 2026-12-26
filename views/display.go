// Copyright (C) 2025 CypherGoat
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <http://www.gnu.org/licenses/>.

package views

// Presentation helpers shared by the swap flow. Nothing in here changes what
// is sent to the API; it only decides how coins, networks and amounts are
// shown to people.

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/CypherGoat/web/cmd/api"
)

// Public numbers. Keep marketing copy, meta tags and FAQ answers in sync by
// reading from here instead of hard-coding counts in templates.

// PublicExchangeCount() is derived from the partner list, rounded down to the
// nearest 5 so the claim stays true as partners come and go.
func PublicExchangeCount() string {
	n := len(ExchangesList)
	if n < 5 {
		return fmt.Sprintf("%d", n)
	}
	return fmt.Sprintf("%d+", (n/5)*5)
}

// PublicCoinCount is derived from coins.json so it can never drift.
func PublicCoinCount() string {
	n := len(getCoins())
	if n == 0 {
		return "80+"
	}
	// Round down to the nearest 10 so the claim stays true as coins come and go.
	return fmt.Sprintf("%d+", (n/10)*10)
}

// networkLabels names the chain a token lives on. Only networks that differ
// from the coin's own ticker are listed: a coin whose ticker equals its
// network is shown on its own.
var networkLabels = map[string]string{
	"eth":       "Ethereum (ERC-20)",
	"tron":      "Tron (TRC-20)",
	"trx":       "Tron (TRC-20)",
	"bsc":       "BNB Smart Chain (BEP-20)",
	"sol":       "Solana (SPL)",
	"poly":      "Polygon",
	"arb":       "Arbitrum One",
	"op":        "Optimism",
	"base":      "Base",
	"algo":      "Algorand",
	"lightning": "Lightning Network",
	"banano":    "Banano",
}

// IsTokenNetwork reports whether the coin is shown with a separate network.
func IsTokenNetwork(ticker, network string) bool {
	return network != "" && !strings.EqualFold(ticker, network)
}

// NetworkLabel is the human name of a network, e.g. "Tron (TRC-20)".
func NetworkLabel(network string) string {
	n := strings.ToLower(network)
	if label, ok := networkLabels[n]; ok {
		return label
	}
	return strings.ToUpper(n)
}

// CoinNetworkNote is the short "on <network>" note shown under a ticker, or
// "" for coins that live on their own chain.
func CoinNetworkNote(ticker, network string) string {
	if !IsTokenNetwork(ticker, network) {
		return ""
	}
	return "on " + NetworkLabel(network)
}

// CoinLabel is the one-line label used anywhere a coin has to fit on a single
// line: "USDT on Tron (TRC-20)" or "XMR".
func CoinLabel(ticker, network string) string {
	t := strings.ToUpper(ticker)
	if note := CoinNetworkNote(ticker, network); note != "" {
		return t + " " + note
	}
	return t
}

func coinDatalistLabel(coin Coin) string {
	label := coin.Name + " - " + strings.ToUpper(coin.Ticker)
	if note := CoinNetworkNote(coin.Ticker, coin.Network); note != "" {
		label += " (" + note + ")"
	}
	return label
}

func coinIconURL(coin Coin) string {
	icon := coin.Icon
	if icon == "" {
		return ""
	}
	if strings.HasPrefix(icon, "/") || strings.HasPrefix(icon, "http") {
		return icon
	}
	return "/" + icon
}

func coinSearchText(coin Coin) string {
	parts := []string{coin.Ticker, coin.Name, coin.Network, NetworkLabel(coin.Network)}
	return strings.ToLower(strings.Join(parts, " "))
}

// FormatAmount formats a quoted amount for display: at most 8 decimals and
// 7 significant digits, trailing zeros removed, no float artefacts. Use it for
// estimates only. Amounts a user must send exactly use FormatFloat.
func FormatAmount(num float64) string {
	if num == 0 || math.IsNaN(num) || math.IsInf(num, 0) {
		return "0"
	}
	abs := math.Abs(num)
	intDigits := 1
	if abs >= 1 {
		intDigits = int(math.Floor(math.Log10(abs))) + 1
	}
	decimals := 7 - intDigits
	if abs < 1 {
		// Keep 7 significant digits for small numbers too, capped at 8 decimals.
		lead := int(math.Floor(-math.Log10(abs))) // zeros after the point
		decimals = lead + 6
	}
	if decimals > 8 {
		decimals = 8
	}
	if decimals < 2 {
		decimals = 2
	}
	s := strconv.FormatFloat(num, 'f', decimals, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimSuffix(s, ".")
	}
	return s
}

// quoteValue is the number a quote is ranked by: what you get in swap mode,
// what you pay in pay mode.
func quoteValue(o api.Estimate, mode string) float64 {
	if mode == "pay" {
		return o.SendAmount
	}
	return o.ReceiveAmount
}

// bestQuote returns the best available (non-blocked, non-zero) value and the
// worst one, plus how many quotes are usable.
func quoteRange(offers api.Estimates, mode string) (best, worst float64, count int) {
	for _, o := range offers.Results {
		if o.SendAmount == 0 || o.Blocked {
			continue
		}
		v := quoteValue(o, mode)
		if v <= 0 {
			continue
		}
		if count == 0 {
			best, worst = v, v
		} else if mode == "pay" {
			best = math.Min(best, v)
			worst = math.Max(worst, v)
		} else {
			best = math.Max(best, v)
			worst = math.Min(worst, v)
		}
		count++
	}
	return
}

// isBestQuote reports whether this offer is the best rate in the list.
func isBestQuote(o api.Estimate, offers api.Estimates, mode string) bool {
	if o.Blocked || o.SendAmount == 0 {
		return false
	}
	best, _, count := quoteRange(offers, mode)
	return count > 0 && quoteValue(o, mode) == best
}

// quoteDelta is how much worse this offer is than the best, e.g. "−0.55%".
// Returns "" for the best offer.
func quoteDelta(ctx context.Context, o api.Estimate, offers api.Estimates, mode string) string {
	best, _, count := quoteRange(offers, mode)
	v := quoteValue(o, mode)
	if count == 0 || best == 0 || v == best || v <= 0 {
		return ""
	}
	var pct float64
	if mode == "pay" {
		pct = (v - best) / best * 100 // you pay more
		return tf(ctx, "quote.delta.pay", pct)
	}
	pct = (best - v) / best * 100 // you get less
	return tf(ctx, "quote.delta.swap", pct)
}

// quoteSummary is the one-line summary above the quote list.
func quoteSummary(ctx context.Context, offers api.Estimates, mode string) string {
	best, worst, count := quoteRange(offers, mode)
	if count == 0 {
		return ""
	}
	if count == 1 {
		return t(ctx, "quote.summary.one")
	}
	if worst == 0 || best == worst {
		return tf(ctx, "quote.summary.n", count)
	}
	var spread float64
	if mode == "pay" {
		spread = (worst - best) / worst * 100
		return tf(ctx, "quote.summary.pay", count, spread)
	}
	spread = (best - worst) / worst * 100
	return tf(ctx, "quote.summary.swap", count, spread)
}

// VerificationLabel is the provider's KYC tier as shown on quotes: "KYC 0"
// (no routine ID checks) up to "KYC 2" (may request ID). Lower is more private.
func VerificationLabel(score int) string {
	return fmt.Sprintf("KYC %d", score)
}

// VerificationTone is the colour family for a verification chip.
func VerificationTone(score int) string {
	switch score {
	case 0:
		return "good"
	case 1:
		return "neutral"
	default:
		return "caution"
	}
}

func verificationDetail(ctx context.Context, score int, log bool) string {
	var s string
	switch score {
	case 0:
		s = t(ctx, "kyc.0")
	case 1:
		s = t(ctx, "kyc.1")
	default:
		s = tf(ctx, "kyc.n", score)
	}
	return s + " " + LogText(ctx, log) + "."
}

// InsuranceLabel describes CypherGoat Shield coverage in plain words.
func InsuranceLabel(ctx context.Context, coverage float64) string {
	if coverage >= 99.95 {
		return t(ctx, "insured.100")
	}
	if coverage < 1 {
		return t(ctx, "insured.lt1")
	}
	return tf(ctx, "insured.n", strconv.FormatFloat(math.Floor(coverage), 'f', 0, 64))
}

// findCoin looks a coin up in coins.json. An empty network matches the coin
// on its own chain first, then any network.
func findCoin(ticker, network string) (Coin, bool) {
	ticker = strings.ToLower(ticker)
	network = strings.ToLower(network)
	coins := getCoins()
	if network == "" {
		network = ticker
	}
	for _, c := range coins {
		if strings.EqualFold(c.Ticker, ticker) && strings.EqualFold(c.Network, network) {
			return c, true
		}
	}
	for _, c := range coins {
		if strings.EqualFold(c.Ticker, ticker) {
			return c, true
		}
	}
	return Coin{Ticker: ticker, Network: network, Name: strings.ToUpper(ticker)}, false
}

// popularCoins is the quick-pick row at the top of the coin picker.
func popularCoins() []Coin {
	picks := [][2]string{{"btc", "btc"}, {"xmr", "xmr"}, {"eth", "eth"}, {"usdt", "tron"}, {"ltc", "ltc"}, {"sol", "sol"}}
	var out []Coin
	for _, p := range picks {
		if c, ok := findCoin(p[0], p[1]); ok {
			out = append(out, c)
		}
	}
	return out
}

// coinTriggerNote is the second line on a selected coin: the network for
// tokens, the coin name otherwise.
func coinTriggerNote(c Coin) string {
	if note := CoinNetworkNote(c.Ticker, c.Network); note != "" {
		return note
	}
	return c.Name
}

func toUpper(s string) string { return strings.ToUpper(s) }

func boolAttr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// bridgeIndex is where the Private Route row goes among the direct quotes:
// before the first one that pays less. -1 when there is no route.
func bridgeIndex(bridge *api.BridgeQuote, offers api.Estimates) int {
	if bridge == nil {
		return -1
	}
	for i, o := range offers.Results {
		if o.SendAmount != 0 && o.ReceiveAmount < bridge.EstimatedReceive {
			return i
		}
	}
	return len(offers.Results)
}

// bridgeDelta is how much less the Private Route pays than the best direct
// quote, e.g. "−0.55%". "" when it pays as much or more.
func bridgeDelta(ctx context.Context, bridge *api.BridgeQuote, offers api.Estimates) string {
	best, _, count := quoteRange(offers, "swap")
	v := bridge.EstimatedReceive
	if count == 0 || best <= 0 || v <= 0 || v >= best {
		return ""
	}
	return tf(ctx, "quote.delta.swap", (best-v)/best*100)
}
