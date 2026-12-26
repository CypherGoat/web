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

package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CypherGoat/web/i18n"
	"github.com/CypherGoat/web/views"
	"github.com/a-h/templ"
	"github.com/jung-kurt/gofpdf"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	goldmarkhtml "github.com/yuin/goldmark/renderer/html"
	"golang.org/x/time/rate"
	"gopkg.in/yaml.v3"

	"github.com/CypherGoat/web/cmd/api"

	"github.com/labstack/echo/v4"
)

func render(c echo.Context, component templ.Component) error {
	return component.Render(c.Request().Context(), c.Response())
}

var (
	transactions = make(map[string]api.Transaction)
	mu           sync.Mutex
)

// Per-IP rate limiters for the nojs estimate path commonly used by bots
type nojsEntry struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

var (
	nojsLimiters   = make(map[string]*nojsEntry)
	nojsLimitersMu sync.Mutex
)

type ghCommitEntry struct {
	SHA     string `json:"sha"`
	HTMLURL string `json:"html_url"`
	Commit  struct {
		Message string `json:"message"`
		Author  struct {
			Date string `json:"date"`
		} `json:"author"`
	} `json:"commit"`
}

type ghStats struct {
	commits       int
	recentCommits []views.GitHubCommit
	openIssues    int
}

var (
	ghStatsCache   *ghStats
	ghStatsCacheAt time.Time
	ghStatsCacheMu sync.Mutex
)

func fetchGitHubStats() ghStats {
	ghStatsCacheMu.Lock()
	defer ghStatsCacheMu.Unlock()
	if ghStatsCache != nil && time.Since(ghStatsCacheAt) < time.Hour {
		return *ghStatsCache
	}
	client := &http.Client{Timeout: 5 * time.Second}
	result := ghStats{}

	// Total commit count via Link header pagination trick
	req, err := http.NewRequest("GET", "https://api.github.com/repos/CypherGoat/web/commits?per_page=1", nil)
	if err == nil {
		req.Header.Set("User-Agent", "CypherGoat-transparency")
		if resp, err := client.Do(req); err == nil {
			resp.Body.Close()
			result.commits = parseGitHubLastPage(resp.Header.Get("Link"))
		}
	}

	// Recent commits
	req2, err := http.NewRequest("GET", "https://api.github.com/repos/CypherGoat/web/commits?per_page=5", nil)
	if err == nil {
		req2.Header.Set("User-Agent", "CypherGoat-transparency")
		if resp2, err := client.Do(req2); err == nil && resp2.StatusCode == 200 {
			var entries []ghCommitEntry
			if json.NewDecoder(resp2.Body).Decode(&entries) == nil {
				for _, e := range entries {
					msg := e.Commit.Message
					if nl := strings.IndexByte(msg, '\n'); nl >= 0 {
						msg = msg[:nl]
					}
					if len(msg) > 72 {
						msg = msg[:69] + "..."
					}
					date := ""
					if t, err := time.Parse(time.RFC3339, e.Commit.Author.Date); err == nil {
						date = t.Format("Jan 2, 2006")
					}
					result.recentCommits = append(result.recentCommits, views.GitHubCommit{
						SHA:     e.SHA[:7],
						Message: msg,
						Date:    date,
						URL:     e.HTMLURL,
					})
				}
			}
			resp2.Body.Close()
		}
	}

	// Open issues from repo endpoint
	req3, err := http.NewRequest("GET", "https://api.github.com/repos/CypherGoat/web", nil)
	if err == nil {
		req3.Header.Set("User-Agent", "CypherGoat-transparency")
		if resp3, err := client.Do(req3); err == nil && resp3.StatusCode == 200 {
			var r struct {
				OpenIssues int `json:"open_issues_count"`
			}
			if json.NewDecoder(resp3.Body).Decode(&r) == nil {
				result.openIssues = r.OpenIssues
			}
			resp3.Body.Close()
		}
	}

	ghStatsCache = &result
	ghStatsCacheAt = time.Now()
	return result
}

// parseGitHubLastPage extracts the last page number from a GitHub Link header.
// It looks for &page= or ?page= to avoid matching per_page=.
func parseGitHubLastPage(link string) int {
	for _, part := range strings.Split(link, ",") {
		part = strings.TrimSpace(part)
		if !strings.Contains(part, `rel="last"`) {
			continue
		}
		for _, prefix := range []string{"&page=", "?page="} {
			if start := strings.Index(part, prefix); start >= 0 {
				sub := part[start+len(prefix):]
				if end := strings.IndexAny(sub, "&>"); end >= 0 {
					sub = sub[:end]
				}
				if n, err := strconv.Atoi(sub); err == nil {
					return n
				}
			}
		}
	}
	return 0
}

func getNojsLimiter(key string) *rate.Limiter {
	nojsLimitersMu.Lock()
	defer nojsLimitersMu.Unlock()
	if e, ok := nojsLimiters[key]; ok {
		e.lastSeen = time.Now()
		return e.limiter
	}
	// 1 request per 10 seconds sustained, burst of 3.
	e := &nojsEntry{
		limiter:  rate.NewLimiter(rate.Every(10*time.Second), 3),
		lastSeen: time.Now(),
	}
	nojsLimiters[key] = e
	return e.limiter
}

func init() {
	// Evict IPs not seen in the last 30 minutes; never resets active limiters.
	go func() {
		for range time.Tick(10 * time.Minute) {
			cutoff := time.Now().Add(-30 * time.Minute)
			nojsLimitersMu.Lock()
			for ip, e := range nojsLimiters {
				if e.lastSeen.Before(cutoff) {
					delete(nojsLimiters, ip)
				}
			}
			nojsLimitersMu.Unlock()
		}
	}()
}

func IndexHandler(c echo.Context) error {
	return views.IndexTempl().Render(c.Request().Context(), c.Response())
}

func CGShieldTermsHandler(c echo.Context) error {
	return views.CGShield().Render(c.Request().Context(), c.Response())
}

func ContactHandler(c echo.Context) error {
	return views.Contact().Render(c.Request().Context(), c.Response())
}

func AffiliateTerms(c echo.Context) error {
	return views.AffiliateTerms().Render(c.Request().Context(), c.Response())
}

func AboutHandler(c echo.Context) error {
	return views.About().Render(c.Request().Context(), c.Response())
}

func CareersHandler(c echo.Context) error {
	return views.Careers().Render(c.Request().Context(), c.Response())
}

func CareerDistributionHandler(c echo.Context) error {
	return views.CareerDistribution().Render(c.Request().Context(), c.Response())
}

func CareerInstitutionalHandler(c echo.Context) error {
	return views.CareerInstitutional().Render(c.Request().Context(), c.Response())
}

func SafeRouteHandler(c echo.Context) error {
	return views.SafeRoute().Render(c.Request().Context(), c.Response())
}

func SimplexBotHandler(c echo.Context) error {
	return views.SimplexBot().Render(c.Request().Context(), c.Response())
}

func MCPHandler(c echo.Context) error {
	return views.MCP().Render(c.Request().Context(), c.Response())
}

func Monerokon2026Handler(c echo.Context) error {
	return views.Monerokon2026(HuntPrizeStatus(), monerokon2026HuntClosed()).Render(c.Request().Context(), c.Response())
}

func Monerokon2026CheckHandler(c echo.Context) error {
	if monerokon2026HuntClosed() {
		return views.HuntError("The MoneroKon scavenger hunt is over. Submissions are closed.").Render(c.Request().Context(), c.Response())
	}
	code := strings.TrimSpace(c.FormValue("code"))
	entry, ok := lookupHuntCode(code)
	if !ok {
		time.Sleep(500 * time.Millisecond)
		return views.HuntError("Invalid code. Double-check the sticker and try again.").Render(c.Request().Context(), c.Response())
	}
	if huntCodeClaimed(code) {
		return views.HuntError("This code has already been claimed.").Render(c.Request().Context(), c.Response())
	}
	return views.HuntCodeResult(strings.ToUpper(code), entry.Label, entry.Prize).Render(c.Request().Context(), c.Response())
}

func Monerokon2026ClaimHandler(c echo.Context) error {
	if monerokon2026HuntClosed() {
		return views.HuntError("The MoneroKon scavenger hunt is over. Submissions are closed.").Render(c.Request().Context(), c.Response())
	}
	code := strings.TrimSpace(c.FormValue("code"))
	contact := strings.TrimSpace(c.FormValue("contact"))

	if contact == "" {
		return views.HuntError("Please enter a valid address or contact.").Render(c.Request().Context(), c.Response())
	}

	entry, ok := lookupHuntCode(code)
	if !ok {
		return views.HuntError("Invalid code.").Render(c.Request().Context(), c.Response())
	}

	if err := recordHuntClaim(code, contact); err != nil {
		if err == errAlreadyClaimed {
			return views.HuntError("This code has already been claimed.").Render(c.Request().Context(), c.Response())
		}
		return views.HuntError("Something went wrong. Please try again.").Render(c.Request().Context(), c.Response())
	}

	return views.HuntSuccess(strings.ToUpper(strings.TrimSpace(code)), entry.Label).Render(c.Request().Context(), c.Response())
}

func TransparencyHandler(c echo.Context) error {
	gh := fetchGitHubStats()
	stats := views.TransparencyStats{
		LastUpdated:   "2026-04-28",
		GitHubCommits: gh.commits,
		GitHubIssues:  gh.openIssues,
		RecentCommits: gh.recentCommits,
	}
	return views.Transparency(stats).Render(c.Request().Context(), c.Response())
}

func TermsHandler(c echo.Context) error {
	return views.Terms().Render(c.Request().Context(), c.Response())

}

func PrivacyPolicyHandler(c echo.Context) error {
	return views.Privacy().Render(c.Request().Context(), c.Response())

}

func AMLPolicyHandler(c echo.Context) error {
	return views.AMLPolicy().Render(c.Request().Context(), c.Response())
}

func AffiliateHandler(c echo.Context) error {
	return views.Affiliate().Render(c.Request().Context(), c.Response())
}

func NotFoundHandler(c echo.Context) error {
	return renderStatus(c, http.StatusNotFound)
}

// GoneHandler serves the not-found page with a 410 so search engines drop
// permanently withdrawn URLs rather than treating them as a soft 404.
func GoneHandler(c echo.Context) error {
	return renderStatus(c, http.StatusGone)
}

func renderStatus(c echo.Context, code int) error {
	c.Response().Status = code
	return views.NotFoundPage().Render(c.Request().Context(), c.Response())
}

func ExchangesHandler(c echo.Context) error {
	return views.Exchanges().Render(c.Request().Context(), c.Response())
}

var blockedExchangesForAnonymousNetworks = map[string]bool{
	"stealthex":  true,
	"changenow":  true,
	"fixedfloat": true,
	"simpleswap": true,
	"nanswap":    true,
}

// tradeInfo builds the client info sent to the API with a new trade. The IP,
// User-Agent and Accept-Language are only included when one of the exchanges
// requires them, on clearnet, Tor and I2P alike.
func tradeInfo(c echo.Context, partners ...string) api.Info {
	for _, partner := range partners {
		if exchangeData, ok := exchangeInfo[strings.ToLower(partner)]; ok && exchangeData.RequireIP {
			return api.Info{
				IP:        c.RealIP(),
				UserAgent: c.Request().Header.Get("User-Agent"),
				LangList:  c.Request().Header.Get("Accept-Language"),
			}
		}
	}
	return api.Info{}
}

func isExchangeBlocked(exchangeName string, isAnonymousNetwork bool) bool {
	if !isAnonymousNetwork {
		return false
	}
	return blockedExchangesForAnonymousNetworks[strings.ToLower(exchangeName)]
}

func ExchangeDetailHandler(c echo.Context) error {
	shortCode := c.Param("shortcode")

	var exchange views.Exchange
	found := false
	for _, ex := range views.ExchangesList {
		if ex.ShortCode == shortCode {
			exchange = ex
			found = true
			break
		}
	}

	if !found {
		return i18n.Redirect(c, http.StatusSeeOther, "/exchanges")
	}

	return views.ExchangeDetail(exchange).Render(c.Request().Context(), c.Response())
}

type ExchangeInfo struct {
	ImageURL  string
	NoTextURL string
	RequireIP bool
}

var exchangeInfo = map[string]ExchangeInfo{
	"alfacash":     {"/exchanges/alfacash.svg", "/exchanges/no-text/alfacash.jpg", true},
	"changee":      {"/exchanges/changee.svg", "", true},
	"changehero":   {"/exchanges/changehero.svg", "/exchanges/no-text/changehero.jpeg", true},
	"changenow":    {"/exchanges/changenow.svg", "", true},
	"coincraddle":  {"/exchanges/coincraddle.png", "", true},
	"exch.cx":      {"/exchanges/exchcx.png", "", false},
	"fixedfloat":   {"/exchanges/fixedfloat-v2.svg", "/exchanges/no-text/fixedfloat.svg", true},
	"majesticbank": {"/exchanges/majesticbank.png", "", false},
	"nanswap":      {"/exchanges/nanswap.svg", "", true},
	"simpleswap":   {"/exchanges/simpleswap.svg", "/exchanges/no-text/simpleswap.svg", true},
	"wizardswap":   {"/exchanges/wizardswap.png", "", false},
	"stealthex":    {"/exchanges/stealthex.svg", "/exchanges/no-text/stealthex.png", true},
	"exolix":       {"/exchanges/exolix.png", "/exchanges/no-text/exolix.png", true},
	"swapuz":       {"/exchanges/swapuz.svg", "/exchanges/no-text/swapuz.png", true},
	"bitcoinvn":    {"/exchanges/bitcoinvn.png", "/exchanges/no-text/bitcoinvn.png", false},
	"xgram":        {"/exchanges/xgram.svg", "", true},
	"pegasusswap":  {"/exchanges/pegasusswap.png", "", false},
	"godex":        {"/exchanges/godex.svg", "/exchanges/no-text/godex.jpg", true},
	"letsexchange": {"/exchanges/letsexchange.svg", "/exchanges/no-text/letsexchange.svg", true},
	"quickex":      {"/exchanges/quickex.png", "", false},
	"silkbyte":     {"/exchanges/silkbyte.png", "", false},
	"etzswap":      {"/exchanges/etz.png", "", false},
	"thorchain":    {"/exchanges/thorchain.png", "/exchanges/no-text/thorchain.png", false},
	"bitxchange":   {"/exchanges/no-text/bitxchange.png", "", false},
	"nexchange":    {"/exchanges/nexchange.PNG", "/exchanges/no-text/nexchange.png", false},
	"stereoswap":   {"/exchanges/stereoswap.png", "/exchanges/no-text/stereoswap.png", false},
	"bitania":      {"/exchanges/bitania.png", "/exchanges/no-text/bitania.jpg", false},
	"ccecash":      {"/exchanges/ccecash.svg", "/exchanges/no-text/ccecash.png", false},
	"baltex":       {"/exchanges/baltex.svg", "/exchanges/no-text/baltex.svg", false},
	"swaponix":     {"/exchanges/swaponix.png", "/exchanges/no-text/swaponix.png", false},
	"fuguswap":     {"/exchanges/fuguswap.svg", "", false},
	"priamex":      {"/exchanges/priamex.png", "/exchanges/no-text/priamex.png", false},
	"mobit":        {"/exchanges/mobit.jpg", "", false},
	"houdiniswap":  {"/exchanges/houdiniswap.png", "", false},
}

func parseCoinValue(value string) (string, string) {
	re := regexp.MustCompile(`^([^\(]+)(?:\(([^)]+)\))?$`)
	matches := re.FindStringSubmatch(value)
	if len(matches) == 3 {
		ticker := matches[1]
		network := matches[2]
		if network == "" {
			network = ticker
		}
		return ticker, network
	}
	return value, value
}

func EstimateHandler(c echo.Context) error {
	coin1 := c.QueryParam("coin1")
	coin2 := c.QueryParam("coin2")

	coin1 = strings.ToLower(coin1)
	coin2 = strings.ToLower(coin2)

	amountStr := c.QueryParam("amount")
	network1 := c.QueryParam("network1")
	network2 := c.QueryParam("network2")
	mode := c.QueryParam("mode")
	// Payment mode is fixed by construction; rate only picks between
	// floating and fixed for forward swaps.
	fixed := mode != "pay" && c.QueryParam("rate") == "fixed"

	nojs := c.QueryParam("nojs")

	amount, err := strconv.ParseFloat(amountStr, 64)
	if err != nil {
		return c.JSON(http.StatusBadRequest, "Error parsing amount")
	}

	if nojs == "true" {
		if !getNojsLimiter(ClientKey(c)).Allow() {
			return c.String(http.StatusTooManyRequests, "Too many requests. Please wait a moment before trying again.")
		}

		sorting := c.QueryParam("sort")

		query := url.Values{}
		for key, values := range c.QueryParams() {
			if key == "sort" {
				continue
			}
			for _, v := range values {
				query.Add(key, v)
			}
		}
		baseQuery := query.Encode()

		if sorting != "kyc" {
			sorting = "rate"
		}

		amountFloat := amount
		if err != nil {
			return views.EstimateTempl(err.Error(), []api.Estimate{}, "", baseQuery, 0, fixed).Render(c.Request().Context(), c.Response())
		}
		if amountFloat == 0 {
			return views.EstimateTempl("amount can't be zero", []api.Estimate{}, "", baseQuery, 0, fixed).Render(c.Request().Context(), c.Response())
		}

		coin1Ticker, network1 := parseCoinValue(coin1)
		coin2Ticker, network2 := parseCoinValue(coin2)

		estimates, err := api.FetchEstimateFromAPI(coin1Ticker, coin2Ticker, amountFloat, false, network1, network2, fixed)
		if err != nil {
			return views.EstimateTempl(err.Error(), []api.Estimate{}, "", baseQuery, 0, fixed).Render(c.Request().Context(), c.Response())
		}

		isAnonymousNetwork, _ := c.Get("isAnonymousNetwork").(bool)

		value_btc := estimates.TradeValue_btc
		value_usd := estimates.TradeValue_fiat

		for i := range estimates.Results {
			// fmt.Println(apiEstimates[i].ExchangeName)

			name := strings.ToLower(estimates.Results[i].ExchangeName)

			if info, ok := exchangeInfo[name]; ok {
				estimates.Results[i].ImageURL = info.ImageURL
				estimates.Results[i].NoTextURL = info.NoTextURL
				for _, ex := range views.ExchangesList {
					if strings.EqualFold(ex.ShortCode, name) {
						estimates.Results[i].CGShield = ex.CGShield
						if ex.CGShield {
							amount := ex.CGSAmountFloat
							fiat := ex.CGSinStable
							if fiat {
								estimates.Results[i].CoveragePercent = math.Min(math.Max(amount/value_usd*100, 0), 100)
							} else {
								estimates.Results[i].CoveragePercent = math.Min(math.Max(amount/value_btc*100, 0), 100)
							}
						}
						break
					}
				}

			} else {
				estimates.Results[i].ImageURL = ""
			}

			estimates.Results[i].Log = exchangeInfo[name].RequireIP
			estimates.Results[i].Blocked = isExchangeBlocked(estimates.Results[i].ExchangeName, isAnonymousNetwork)

		}

		if sorting == "kyc" {
			sort.SliceStable(estimates.Results, func(i, j int) bool {
				if estimates.Results[i].KYCScore == estimates.Results[j].KYCScore {
					return estimates.Results[i].ReceiveAmount > estimates.Results[j].ReceiveAmount
				}
				return estimates.Results[i].KYCScore < estimates.Results[j].KYCScore
			})
		}

		return views.EstimateTempl("", estimates.Results, sorting, baseQuery, estimates.EstimateId, fixed).Render(c.Request().Context(), c.Response())
	}

	var estimates api.Estimates

	if mode == "pay" {
		estimates, err = api.FetchPaymentEstimateFromAPI(coin1, coin2, amount, network1, network2)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, fmt.Sprintf("%s", err.Error()))
		}
	} else {
		// Run the normal split concurrently with the main estimate fetch.
		type splitPairResult struct {
			rate, kyc0 *api.SplitSuggestion
		}
		// Split and Private Route trades run at floating rates, so a
		// fixed-rate request asks for neither.
		var normalSplitCh chan splitPairResult
		if !fixed {
			normalSplitCh = make(chan splitPairResult, 1)
			go func() {
				r, k, _ := api.FetchSplitEstimatesFromAPI(coin1, coin2, amount, network1, network2, false)
				normalSplitCh <- splitPairResult{r, k}
			}()
		}

		// Private Route (coin1 -> XMR -> coin2) quote, also concurrent.
		// Not offered for XMR pairs: a direct swap already covers those.
		var bridgeCh chan *api.BridgeQuote
		if !fixed && !strings.EqualFold(coin1, "xmr") && !strings.EqualFold(coin2, "xmr") {
			bridgeCh = make(chan *api.BridgeQuote, 1)
			go func() {
				q, err := api.FetchBridgeEstimateFromAPI(coin1, coin2, network1, network2, amount)
				if err != nil || q == nil || q.EstimatedReceive <= 0 {
					q = nil
				}
				bridgeCh <- q
			}()
		}

		estimates, err = api.FetchEstimateFromAPI(coin1, coin2, amount, false, network1, network2, fixed)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, fmt.Sprintf("%s", err.Error()))
		}

		// One shared deadline for the side quotes (split, private route), so
		// waiting on one doesn't add to the time spent waiting on the other.
		sideDeadline := time.Now().Add(8 * time.Second)

		var rateSplit, kycSplit *api.SplitSuggestion
		if normalSplitCh != nil && estimates.TradeValue_btc >= 0.7 {
			select {
			case p := <-normalSplitCh:
				rateSplit, kycSplit = p.rate, p.kyc0
			case <-time.After(time.Until(sideDeadline)):
			}

			// For large trades (>=10 BTC) force a split even with no rate gain.
			// Only run the forced call when actually needed — it's expensive.
			if estimates.TradeValue_btc >= 10 && (rateSplit == nil || kycSplit == nil) {
				r, k, _ := api.FetchSplitEstimatesFromAPI(coin1, coin2, amount, network1, network2, true)
				if rateSplit == nil {
					rateSplit = r
				}
				if kycSplit == nil {
					kycSplit = k
				}
			}
		}

		var bridge *api.BridgeQuote
		if bridgeCh != nil {
			// Take a quote that is already in first: with the deadline passed,
			// a two-way select would pick at random between the two.
			select {
			case bridge = <-bridgeCh:
			default:
				select {
				case bridge = <-bridgeCh:
				case <-time.After(time.Until(sideDeadline)):
				}
			}
		}

		estimates.Coin1 = coin1
		estimates.Coin2 = coin2
		estimates.Amount = amount
		estimates.Network1 = network1
		estimates.Network2 = network2

		isAnonymousNetwork, _ := c.Get("isAnonymousNetwork").(bool)
		bridge = decorateBridgeQuote(bridge, isAnonymousNetwork)
		value_btc := estimates.TradeValue_btc
		value_usd := estimates.TradeValue_fiat
		for i := range estimates.Results {
			name := strings.ToLower(estimates.Results[i].ExchangeName)
			if info, ok := exchangeInfo[name]; ok {
				estimates.Results[i].ImageURL = info.ImageURL
				estimates.Results[i].NoTextURL = info.NoTextURL
				for _, ex := range views.ExchangesList {
					if strings.EqualFold(ex.ShortCode, name) {
						estimates.Results[i].CGShield = ex.CGShield
						if ex.CGShield {
							cgAmt := ex.CGSAmountFloat
							fiat := ex.CGSinStable
							if fiat {
								estimates.Results[i].CoveragePercent = math.Min(math.Max(cgAmt/value_usd*100, 0), 100)
							} else {
								estimates.Results[i].CoveragePercent = math.Min(math.Max(cgAmt/value_btc*100, 0), 100)
							}
						}
						break
					}
				}
			}
			estimates.Results[i].Log = exchangeInfo[name].RequireIP
			estimates.Results[i].Blocked = isExchangeBlocked(estimates.Results[i].ExchangeName, isAnonymousNetwork)
		}
		return views.EstimateCard(estimates, mode, rateSplit, kycSplit, bridge).Render(c.Request().Context(), c.Response())
	}

	isAnonymousNetwork, _ := c.Get("isAnonymousNetwork").(bool)

	value_btc := estimates.TradeValue_btc
	value_usd := estimates.TradeValue_fiat
	for i := range estimates.Results {

		name := strings.ToLower(estimates.Results[i].ExchangeName)

		if info, ok := exchangeInfo[name]; ok {
			estimates.Results[i].ImageURL = info.ImageURL
			estimates.Results[i].NoTextURL = info.NoTextURL
			for _, ex := range views.ExchangesList {
				if strings.EqualFold(ex.ShortCode, name) {
					estimates.Results[i].CGShield = ex.CGShield
					if ex.CGShield {
						amount := ex.CGSAmountFloat
						fiat := ex.CGSinStable
						if fiat {
							estimates.Results[i].CoveragePercent = math.Min(math.Max(amount/value_usd*100, 0), 100)
						} else {
							estimates.Results[i].CoveragePercent = math.Min(math.Max(amount/value_btc*100, 0), 100)
						}
					}
					break
				}
			}
		}

		estimates.Results[i].Log = exchangeInfo[name].RequireIP
		estimates.Results[i].Blocked = isExchangeBlocked(estimates.Results[i].ExchangeName, isAnonymousNetwork)

	}

	return views.EstimateCard(estimates, mode, nil, nil, nil).Render(c.Request().Context(), c.Response())
}

func Step2Handler(c echo.Context) error {
	coin1 := c.QueryParam("coin1")
	coin2 := c.QueryParam("coin2")
	network1 := c.QueryParam("network1")
	network2 := c.QueryParam("network2")
	amountStr := c.QueryParam("amount")
	mode := c.QueryParam("mode")

	amount, err := strconv.ParseFloat(amountStr, 64)
	if err != nil {
		return c.JSON(http.StatusBadRequest, "Error parsing amount")
	}
	partner := c.QueryParam("partner")
	receiveamountStr := c.QueryParam("receiveamount")
	receiveamount, err := strconv.ParseFloat(receiveamountStr, 64)
	if err != nil {
		return c.JSON(http.StatusBadRequest, "Error parsing receive amount")
	}

	estimateIdStr := c.QueryParam("estimateid")
	estimateId := 0
	if estimateIdStr != "" {
		estimateId, _ = strconv.Atoi(estimateIdStr)
	}
	fixed := mode != "pay" && c.QueryParam("rate") == "fixed"

	var estimate api.Estimate
	estimate.Coin1 = coin1
	estimate.Coin2 = coin2
	estimate.ExchangeName = partner
	estimate.Network1 = network1
	estimate.Network2 = network2

	// In payment mode, amount is what user wants to receive, receiveamount is what they need to send
	if mode == "pay" {
		estimate.SendAmount = receiveamount // What user needs to send
		estimate.ReceiveAmount = amount     // What user wants to receive
	} else {
		estimate.SendAmount = amount           // What user wants to send
		estimate.ReceiveAmount = receiveamount // What user will receive
	}

	for _, ex := range views.ExchangesList {
		if strings.EqualFold(ex.ShortCode, partner) {
			estimate.CGSAmount = ex.CGAmount
			break
		}
	}
	name := strings.ToLower(estimate.ExchangeName)
	if info, ok := exchangeInfo[name]; ok {
		estimate.ImageURL = info.ImageURL
	}

	return views.AddressForm(estimate, false, mode, estimateId, fixed).Render(c.Request().Context(), c.Response())
}

func Step3Handler(c echo.Context) error {
	coin1 := c.QueryParam("coin1")
	coin2 := c.QueryParam("coin2")
	network1 := c.QueryParam("network1")
	network2 := c.QueryParam("network2")
	amountStr := c.QueryParam("amount")
	amount, err := strconv.ParseFloat(amountStr, 64)
	if err != nil {
		return c.JSON(http.StatusBadRequest, "error parsing amount")
	}
	partner := c.QueryParam("partner")
	address := c.QueryParam("address")
	mode := c.QueryParam("mode")
	fixed := mode != "pay" && c.QueryParam("rate") == "fixed"

	estimateIdStr := c.QueryParam("estimateid")
	estimateId := 0
	if estimateIdStr != "" {
		estimateId, _ = strconv.Atoi(estimateIdStr)
	}

	info := tradeInfo(c, partner)

	affiliate := ""
	affiliateCookie, err := c.Cookie("affiliate")
	if err == nil && affiliateCookie.Value != "" {
		affiliate = affiliateCookie.Value
	}

	// Get anonymous network status from middleware
	isAnonymousNetwork, _ := c.Get("isAnonymousNetwork").(bool)
	source := "clearnet-main"
	if isAnonymousNetwork {
		source = "anonnet"
	}

	var transaction api.Transaction

	// Check if it's payment mode and call the appropriate API
	if mode == "pay" {
		// In payment mode, 'amount' is what the user wants to receive
		err, transaction = api.CreatePaymentFromAPI(coin1, coin2, amount, address, partner, network1, network2, affiliate, info, source, estimateId)
	} else {
		// In swap mode, 'amount' is what the user wants to send
		err, transaction = api.CreateTradeFromAPI(coin1, coin2, amount, address, partner, network1, network2, affiliate, info, source, estimateId, fixed)
	}

	if err != nil || transaction.Id == "" {
		var estimate api.Estimate
		estimate.Coin1 = coin1
		estimate.Coin2 = coin2
		estimate.SendAmount = amount
		estimate.ExchangeName = partner
		estimate.ReceiveAmount = amount
		estimate.Network1 = network1
		estimate.Network2 = network2

		return views.AddressForm(estimate, true, mode, estimateId, fixed).Render(c.Request().Context(), c.Response())
	}

	return i18n.Redirect(c, http.StatusSeeOther, "/transaction/"+transaction.CGID)
}

func SplitStep2Handler(c echo.Context) error {
	coin1 := c.QueryParam("coin1")
	coin2 := c.QueryParam("coin2")
	network1 := c.QueryParam("network1")
	network2 := c.QueryParam("network2")
	partner1 := c.QueryParam("partner1")
	partner2 := c.QueryParam("partner2")

	amount1, err := strconv.ParseFloat(c.QueryParam("amount1"), 64)
	if err != nil || amount1 <= 0 {
		return c.JSON(http.StatusBadRequest, "Error parsing amount1")
	}
	amount2, err := strconv.ParseFloat(c.QueryParam("amount2"), 64)
	if err != nil || amount2 <= 0 {
		return c.JSON(http.StatusBadRequest, "Error parsing amount2")
	}
	receive1, err := strconv.ParseFloat(c.QueryParam("receive1"), 64)
	if err != nil || receive1 <= 0 {
		return c.JSON(http.StatusBadRequest, "Error parsing receive1")
	}
	receive2, err := strconv.ParseFloat(c.QueryParam("receive2"), 64)
	if err != nil || receive2 <= 0 {
		return c.JSON(http.StatusBadRequest, "Error parsing receive2")
	}

	estimateIdStr := c.QueryParam("estimateid")

	split := api.SplitSuggestion{
		Part1:        api.SplitPart{Exchange: partner1, SendAmount: amount1, ReceiveAmount: receive1},
		Part2:        api.SplitPart{Exchange: partner2, SendAmount: amount2, ReceiveAmount: receive2},
		TotalReceive: receive1 + receive2,
	}

	return views.SplitAddressForm(coin1, coin2, network1, network2, split, estimateIdStr, false).Render(c.Request().Context(), c.Response())
}

func SplitStep3Handler(c echo.Context) error {
	coin1 := c.QueryParam("coin1")
	coin2 := c.QueryParam("coin2")
	network1 := c.QueryParam("network1")
	network2 := c.QueryParam("network2")
	amount1Str := c.QueryParam("amount1")
	amount2Str := c.QueryParam("amount2")
	partner1 := c.QueryParam("partner1")
	partner2 := c.QueryParam("partner2")
	address := c.QueryParam("address")
	receive1Str := c.QueryParam("receive1")
	receive2Str := c.QueryParam("receive2")

	// Input validation before hitting the exchanges.
	if address == "" {
		return c.JSON(http.StatusBadRequest, "address is required")
	}
	if partner1 == "" || partner2 == "" {
		return c.JSON(http.StatusBadRequest, "partner1 and partner2 are required")
	}
	if strings.EqualFold(partner1, partner2) {
		return c.JSON(http.StatusBadRequest, "partner1 and partner2 must be different exchanges")
	}

	amount1, err := strconv.ParseFloat(amount1Str, 64)
	if err != nil || amount1 <= 0 {
		return c.JSON(http.StatusBadRequest, "error parsing amount1")
	}
	amount2, err := strconv.ParseFloat(amount2Str, 64)
	if err != nil || amount2 <= 0 {
		return c.JSON(http.StatusBadRequest, "error parsing amount2")
	}
	receive1, err := strconv.ParseFloat(receive1Str, 64)
	if err != nil || receive1 <= 0 {
		return c.JSON(http.StatusBadRequest, "error parsing receive1")
	}
	receive2, err := strconv.ParseFloat(receive2Str, 64)
	if err != nil || receive2 <= 0 {
		return c.JSON(http.StatusBadRequest, "error parsing receive2")
	}

	split := api.SplitSuggestion{
		Part1:        api.SplitPart{Exchange: partner1, SendAmount: amount1, ReceiveAmount: receive1},
		Part2:        api.SplitPart{Exchange: partner2, SendAmount: amount2, ReceiveAmount: receive2},
		TotalReceive: receive1 + receive2,
	}

	info := tradeInfo(c, partner1, partner2)
	isAnonymousNetwork, _ := c.Get("isAnonymousNetwork").(bool)
	source := "clearnet-main"
	if isAnonymousNetwork {
		source = "anonnet"
	}

	affiliate := ""
	if cookie, err := c.Cookie("affiliate"); err == nil {
		affiliate = cookie.Value
	}

	estimateId, _ := strconv.Atoi(c.QueryParam("estimateid"))

	result, apiErr := api.CreateSplitTradeFromAPI(
		coin1, coin2, network1, network2,
		partner1, partner2,
		amount1, amount2,
		address, affiliate, info, source, estimateId,
	)

	if apiErr != nil {
		return views.SplitAddressForm(coin1, coin2, network1, network2, split, c.QueryParam("estimateid"), true).Render(c.Request().Context(), c.Response())
	}

	// If both legs failed, show the address form with the error flag.
	if result.Transaction1.CGID == "" && result.Transaction2.CGID == "" {
		return views.SplitAddressForm(coin1, coin2, network1, network2, split, c.QueryParam("estimateid"), true).Render(c.Request().Context(), c.Response())
	}

	return views.SplitTransactionPage(result.Transaction1, result.Transaction2, split, result.Leg1Error, result.Leg2Error).Render(c.Request().Context(), c.Response())
}

// unknownExchangeKYC is assumed for an exchange missing from ExchangesList:
// the strictest tier, so an unknown leg never makes a route look private.
const unknownExchangeKYC = 2

func exchangeKYCScore(name string) int {
	for _, ex := range views.ExchangesList {
		if strings.EqualFold(ex.ShortCode, name) {
			return ex.KYCScore
		}
	}
	return unknownExchangeKYC
}

// decorateBridgeQuote sets the display fields of a Private Route quote so it
// can sit in the quote list like any provider: its KYC score is the stricter
// of the two legs. Returns nil when either leg's exchange is blocked for this
// visitor, since the route could not be created.
func decorateBridgeQuote(q *api.BridgeQuote, isAnonymousNetwork bool) *api.BridgeQuote {
	if q == nil {
		return nil
	}
	for _, ex := range []string{q.Leg1.Exchange, q.Leg2.Exchange} {
		if isExchangeBlocked(ex, isAnonymousNetwork) {
			return nil
		}
		if k := exchangeKYCScore(ex); k > q.KYCScore {
			q.KYCScore = k
		}
		if exchangeInfo[strings.ToLower(ex)].RequireIP {
			q.Log = true
		}
	}
	return q
}

// parseBridgeQuote rebuilds the quoted Private Route from the query string
// carried through step 2 and step 3.
func parseBridgeQuote(c echo.Context) (api.BridgeQuote, error) {
	coin1 := c.QueryParam("coin1")
	coin2 := c.QueryParam("coin2")
	exchange1 := c.QueryParam("exchange1")
	exchange2 := c.QueryParam("exchange2")

	if coin1 == "" || coin2 == "" || c.QueryParam("network1") == "" || c.QueryParam("network2") == "" {
		return api.BridgeQuote{}, fmt.Errorf("coin1, coin2, network1 and network2 are required")
	}
	if strings.EqualFold(coin1, "xmr") || strings.EqualFold(coin2, "xmr") {
		return api.BridgeQuote{}, fmt.Errorf("private route is not available for XMR pairs")
	}
	if exchange1 == "" || exchange2 == "" {
		return api.BridgeQuote{}, fmt.Errorf("exchange1 and exchange2 are required")
	}
	if strings.EqualFold(exchange1, exchange2) {
		return api.BridgeQuote{}, fmt.Errorf("exchange1 and exchange2 must be different exchanges")
	}

	parse := func(name string) (float64, error) {
		v, err := strconv.ParseFloat(c.QueryParam(name), 64)
		if err != nil || v <= 0 || math.IsInf(v, 0) || math.IsNaN(v) {
			return 0, fmt.Errorf("error parsing %s", name)
		}
		return v, nil
	}
	amount, err := parse("amount")
	if err != nil {
		return api.BridgeQuote{}, err
	}
	xmrAmount, err := parse("xmramount")
	if err != nil {
		return api.BridgeQuote{}, err
	}
	finalAmount, err := parse("finalamount")
	if err != nil {
		return api.BridgeQuote{}, err
	}

	return api.BridgeQuote{
		Leg1: api.BridgeLeg{
			Exchange: exchange1, Coin1: coin1, Coin2: "xmr",
			SendAmount: amount, ReceiveAmount: xmrAmount,
		},
		Leg2: api.BridgeLeg{
			Exchange: exchange2, Coin1: "xmr", Coin2: coin2,
			SendAmount: xmrAmount, ReceiveAmount: finalAmount,
		},
		EstimatedReceive: finalAmount,
	}, nil
}

func BridgeStep2Handler(c echo.Context) error {
	quote, err := parseBridgeQuote(c)
	if err != nil {
		return c.JSON(http.StatusBadRequest, err.Error())
	}
	return views.BridgeAddressForm(
		c.QueryParam("coin1"), c.QueryParam("coin2"),
		c.QueryParam("network1"), c.QueryParam("network2"),
		quote, c.QueryParam("estimateid"), false,
	).Render(c.Request().Context(), c.Response())
}

func BridgeStep3Handler(c echo.Context) error {
	quote, err := parseBridgeQuote(c)
	if err != nil {
		return c.JSON(http.StatusBadRequest, err.Error())
	}
	coin1 := c.QueryParam("coin1")
	coin2 := c.QueryParam("coin2")
	network1 := c.QueryParam("network1")
	network2 := c.QueryParam("network2")
	address := c.QueryParam("address")
	estimateIdStr := c.QueryParam("estimateid")

	if address == "" {
		return views.BridgeAddressForm(coin1, coin2, network1, network2, quote, estimateIdStr, true).Render(c.Request().Context(), c.Response())
	}

	info := tradeInfo(c, quote.Leg1.Exchange, quote.Leg2.Exchange)

	isAnonymousNetwork, _ := c.Get("isAnonymousNetwork").(bool)
	source := "clearnet-main"
	if isAnonymousNetwork {
		source = "anonnet"
	}

	affiliate := ""
	if cookie, err := c.Cookie("affiliate"); err == nil {
		affiliate = cookie.Value
	}

	// Pin both legs to the exchanges the user was quoted.
	result, apiErr := api.CreateBridgeTradeFromAPI(
		coin1, coin2, network1, network2, address, quote.Leg1.SendAmount,
		affiliate, quote.Leg1.Exchange, quote.Leg2.Exchange, source, info,
	)
	// Leg 1 holds the only deposit address: without it there is nothing the
	// user can act on.
	if apiErr != nil || result.Transaction1.CGID == "" || result.Transaction1.Address == "" {
		return views.BridgeAddressForm(coin1, coin2, network1, network2, quote, estimateIdStr, true).Render(c.Request().Context(), c.Response())
	}

	// Redirect so a reload or back-and-resubmit can't create a second pair
	// of orders, and the deposit page has a URL the user can return to.
	return i18n.Redirect(c, http.StatusSeeOther, "/bridge/"+url.PathEscape(result.Transaction1.CGID))
}

// BridgeTransactionHandler shows a whole Private Route trade. id may be
// either leg's CGID; the page is always addressed by leg 1.
func BridgeTransactionHandler(c echo.Context) error {
	id := c.Param("id")
	notFound := func() error {
		c.Response().Header().Set(echo.HeaderContentType, echo.MIMETextHTMLCharsetUTF8)
		c.Response().WriteHeader(http.StatusNotFound)
		return views.TrackPage("We couldn't find a swap with that ID. Check it and try again, or contact support.", id).Render(c.Request().Context(), c.Response())
	}

	err, tx := api.GetTransactionFromAPI(id)
	if err != nil {
		return notFound()
	}
	switch tx.BridgeLeg {
	case 1:
	case 2:
		if tx.BridgePeer == "" {
			return notFound()
		}
		return i18n.Redirect(c, http.StatusSeeOther, "/bridge/"+url.PathEscape(tx.BridgePeer))
	default:
		// Not a private route: the normal page is the right one.
		return i18n.Redirect(c, http.StatusSeeOther, "/transaction/"+url.PathEscape(id))
	}

	var tx2 api.Transaction
	if tx.BridgePeer != "" {
		if err, t2 := api.GetTransactionFromAPI(tx.BridgePeer); err == nil && t2.BridgeLeg == 2 {
			tx2 = t2
		}
	}
	return views.BridgeTransactionPage(tx, tx2).Render(c.Request().Context(), c.Response())
}

func CGPayHandler(c echo.Context) error {
	coin1 := c.QueryParam("coin1")
	network1 := c.QueryParam("network1")
	address := c.QueryParam("address")

	amount_str := c.QueryParam("amount")
	amount, err := strconv.ParseFloat(amount_str, 64)
	if err != nil {
		return c.JSON(http.StatusBadRequest, "error parsing amount")
	}

	return views.CGPayForm(coin1, network1, amount, address, "").Render(c.Request().Context(), c.Response())
}

func CGPayCreateHandler(c echo.Context) error {
	coin1 := c.QueryParam("coin1")
	coin2 := c.QueryParam("coin2")
	network1 := c.QueryParam("network1")
	network2 := c.QueryParam("network2")
	amountStr := c.QueryParam("amount")
	amount, err := strconv.ParseFloat(amountStr, 64)
	if err != nil {
		return c.JSON(http.StatusBadRequest, "error parsing amount")
	}
	partner := c.QueryParam("partner")
	address := c.QueryParam("address")

	info := tradeInfo(c, partner)

	affiliate := ""
	affiliateCookie, err := c.Cookie("affiliate")
	if err == nil && affiliateCookie.Value != "" {
		affiliate = affiliateCookie.Value
	}

	// Get anonymous network status from middleware
	isAnonymousNetwork, _ := c.Get("isAnonymousNetwork").(bool)
	source := "clearnet-main"
	if isAnonymousNetwork {
		source = "anonnet"
	}

	err, transaction := api.CreateQuickPaymentFromAPI(coin1, coin2, amount, address, network1, network2, affiliate, info, source)

	if err != nil {
		fmt.Printf("API Error: %v\n", err)
		return views.CGPayForm(coin1, network1, amount, address, err.Error()).Render(c.Request().Context(), c.Response())
	}

	if transaction.Id == "" && transaction.CGID == "" {
		fmt.Printf("Transaction missing both Id and CGID fields\n")
		return views.CGPayForm(coin1, network1, amount, address, "Transaction creation failed - no transaction ID returned").Render(c.Request().Context(), c.Response())
	}

	transactionID := transaction.CGID
	if transactionID == "" {
		transactionID = transaction.Id
	}

	if transactionID == "" {
		fmt.Printf("Both transaction.CGID and transaction.Id are empty\n")
		return views.CGPayForm(coin1, network1, amount, address, "Transaction creation failed - invalid transaction ID").Render(c.Request().Context(), c.Response())
	}

	return i18n.Redirect(c, http.StatusSeeOther, "/transaction/"+transactionID+"?cg-pay=true")
}

func containsIgnoreCase(s, substr string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(substr))
}

func GetTransactionHandler(c echo.Context) error {
	id := c.Param("id")
	cgPay := false
	if v := c.QueryParam("cg-pay"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cgPay = b
		}
	}

	err, transaction := api.GetTransactionFromAPI(id)
	if err != nil {
		c.Response().Header().Set(echo.HeaderContentType, echo.MIMETextHTMLCharsetUTF8)
		c.Response().WriteHeader(http.StatusNotFound)
		return views.TrackPage("We couldn't find a swap with that ID. Check it and try again, or contact support.", id).Render(c.Request().Context(), c.Response())
	}

	// Private Route legs have their own page: leg 2 is funded by leg 1, and
	// the generic page would ask the user to deposit into it.
	if transaction.BridgeLeg != 0 {
		return i18n.Redirect(c, http.StatusSeeOther, "/bridge/"+url.PathEscape(id))
	}

	largeTradeCode := largeTradeInviteCode(transaction)
	largeTradeEligible := !transaction.Done && largeTradeInviteEligible(transaction)

	return views.TransactionPage(transaction, cgPay, largeTradeCode, largeTradeEligible).Render(c.Request().Context(), c.Response())

}

// largeTradeInviteCode checks whether a completed transaction qualifies for
// an automatic Pro invite and, if so, requests one. It re-derives the
// trade's fiat value from the estimate API since Transaction itself doesn't
// carry one; the threshold and the one-per-day-per-coin-pair cap are
// re-enforced server-side by Pro, this is just what decides whether to ask
// at all. Failures (not qualifying, Pro unreachable, cap already hit) are
// silent - they just mean no code shows on the completion screen.
func largeTradeInviteCode(transaction api.Transaction) string {
	if !transaction.Done || transaction.CGID == "" {
		return ""
	}
	// Value the trade on what the exchange actually received, not the amount
	// requested at creation: a swap "for" 2 BTC funded with 0.001 BTC must not
	// earn a large-trade invite. Unverifiable trades don't qualify.
	if transaction.VerifiedSendAmount <= 0 {
		return ""
	}

	valueUSD, err := tradeValues.valueUSD(transaction, transaction.VerifiedSendAmount)
	if err != nil || valueUSD < api.LargeTradeThresholdUSD() {
		return ""
	}

	pair := strings.ToUpper(transaction.Coin1) + "/" + strings.ToUpper(transaction.Coin2)
	code, err := api.RequestLargeTradeInvite(transaction.CGID, pair, transaction.DestinationAddress, valueUSD)
	if err != nil {
		fmt.Printf("large trade invite: %v\n", err)
		return ""
	}
	return code
}

// largeTradeInviteEligible reports whether an in-flight trade currently
// qualifies for a Pro invite (threshold, payout address and pair cap are all
// checked by Pro), so the page can tell the user to complete it. Failures
// read as "not eligible".
func largeTradeInviteEligible(transaction api.Transaction) bool {
	if transaction.CGID == "" {
		fmt.Printf("large trade banner: transaction has no CGID (id %s)\n", transaction.Id)
		return false
	}
	if transaction.DestinationAddress == "" {
		fmt.Printf("large trade banner %s: no DestinationAddress on transaction from API\n", transaction.CGID)
		return false
	}
	valueUSD, err := tradeValues.valueUSD(transaction, transaction.SendAmount)
	if err != nil {
		return false
	}
	if valueUSD < api.LargeTradeThresholdUSD() {
		return false
	}
	pair := strings.ToUpper(transaction.Coin1) + "/" + strings.ToUpper(transaction.Coin2)
	ok := api.CheckLargeTradeInviteEligible(transaction.CGID, pair, transaction.DestinationAddress, valueUSD)
	if !ok {
		fmt.Printf("large trade banner %s: Pro says not eligible (value $%.2f, pair %s)\n", transaction.CGID, valueUSD, pair)
	}
	return ok
}

func getCoinName(ticker string) string {
	defaultName := strings.ToUpper(ticker)

	jsonFile, err := os.ReadFile("static/coins.json")
	if err != nil {
		fmt.Printf("Error reading coins.json: %v\n", err)
		return defaultName
	}

	type Coin struct {
		Ticker  string `json:"ticker"`
		Name    string `json:"name"`
		Network string `json:"network"`
	}

	var coins []Coin
	if err := json.Unmarshal(jsonFile, &coins); err != nil {
		fmt.Printf("Error parsing coins.json: %v\n", err)
		return defaultName
	}

	for _, coin := range coins {
		if strings.EqualFold(coin.Ticker, ticker) &&
			(coin.Network == ticker || coin.Network == "") {
			return coin.Name
		}
	}

	for _, coin := range coins {
		if strings.EqualFold(coin.Ticker, ticker) {
			return coin.Name
		}
	}

	return defaultName
}

func CoinExchangeScreenHandler(c echo.Context) error {
	coin := c.Param("coin")

	coinName, exists := coinExists(coin)
	if !exists {
		return i18n.Redirect(c, http.StatusSeeOther, "/")
	}

	return views.CoinExchangeScreen(coin, coinName).Render(c.Request().Context(), c.Response())
}

func coinExists(ticker string) (string, bool) {
	jsonFile, err := os.ReadFile("static/coins.json")
	if err != nil {
		fmt.Printf("Error reading coins.json: %v\n", err)
		return "", false
	}

	type Coin struct {
		Ticker  string `json:"ticker"`
		Name    string `json:"name"`
		Network string `json:"network"`
	}

	var coins []Coin
	if err := json.Unmarshal(jsonFile, &coins); err != nil {
		fmt.Printf("Error parsing coins.json: %v\n", err)
		return "", false
	}

	for _, coin := range coins {
		if strings.EqualFold(coin.Ticker, ticker) &&
			(coin.Network == ticker || coin.Network == "") {
			return coin.Name, true
		}
	}

	for _, coin := range coins {
		if strings.EqualFold(coin.Ticker, ticker) {
			return coin.Name, true
		}
	}

	return "", false
}

func HealthHandler(c echo.Context) error {
	c.String(http.StatusOK, "OK")
	return nil
}

func RobotsHandler(c echo.Context) error {
	c.Response().Header().Set(echo.HeaderContentType, "text/plain")

	robots := `User-agent: *
Allow: /
Sitemap: https://cyphergoat.com/sitemap.xml
`

	return c.String(http.StatusOK, robots)
}
func SitemapHandler(c echo.Context) error {
	c.Response().Header().Set(echo.HeaderContentType, "application/xml")

	sitemap := `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`

	// Add static pages
	staticPages := []struct {
		Path       string
		ChangeFreq string
		Priority   string
	}{
		{"/", "daily", "1.0"},
		{"/about", "monthly", "0.8"},
		{"/careers", "monthly", "0.6"},
		{"/careers/distribution", "monthly", "0.5"},
		{"/careers/institutional", "monthly", "0.5"},
		{"/exchanges", "weekly", "0.9"},
		{"/guides", "weekly", "0.8"},
		{"/terms", "monthly", "0.7"},
		{"/privacy", "monthly", "0.7"},
		{"/aml-policy", "monthly", "0.7"},
		{"/contact", "monthly", "0.8"},
		{"/affiliate", "weekly", "0.9"},
		{"/affiliate/terms", "monthly", "0.7"},
		{"/cyphergoat-shield", "monthly", "0.6"},
		{"/transparency", "monthly", "0.7"},
		{"/blog", "daily", "0.9"},
		{"/this-week-in-monero", "weekly", "0.9"},
	}

	baseURL := "https://cyphergoat.com"

	for _, page := range staticPages {
		sitemap += fmt.Sprintf(`
  <url>
    <loc>%s%s</loc>
    <changefreq>%s</changefreq>
    <priority>%s</priority>
  </url>`, baseURL, page.Path, page.ChangeFreq, page.Priority)
	}

	jsonFile, err := os.ReadFile("static/coins.json")
	if err == nil {
		type Coin struct {
			Ticker  string `json:"ticker"`
			Name    string `json:"name"`
			Network string `json:"network"`
		}

		var coins []Coin
		if err := json.Unmarshal(jsonFile, &coins); err == nil {
			uniqueTickers := make(map[string]bool)

			for _, coin := range coins {
				ticker := strings.ToLower(coin.Ticker)
				if _, exists := uniqueTickers[ticker]; !exists {
					uniqueTickers[ticker] = true

					sitemap += fmt.Sprintf(`
  <url>
    <loc>%s/swap/%s</loc>
    <changefreq>daily</changefreq>
    <priority>0.8</priority>
  </url>`, baseURL, ticker)
				}
			}
		}
	}

	for _, ex := range views.ExchangesList {
		sitemap += fmt.Sprintf(`
  <url>
    <loc>%s/exchange/%s</loc>
    <changefreq>monthly</changefreq>
    <priority>0.7</priority>
  </url>`, baseURL, ex.ShortCode)
	}

	posts, err := loadAllBlogPosts()
	if err == nil {
		for _, post := range posts {
			if strings.HasPrefix(post.Slug, "twim-") {
				issueSlug := strings.Replace(post.Slug, "twim-", "issue-", 1)
				sitemap += fmt.Sprintf(`
  <url>
    <loc>%s/this-week-in-monero/%s</loc>
    <changefreq>weekly</changefreq>
    <priority>0.8</priority>
  </url>`, baseURL, issueSlug)
			} else {
				sitemap += fmt.Sprintf(`
  <url>
    <loc>%s/blog/%s</loc>
    <changefreq>monthly</changefreq>
    <priority>0.7</priority>
  </url>`, baseURL, post.Slug)
			}
		}
	}

	sitemap += `
</urlset>`

	return c.String(http.StatusOK, sitemap)
}

// func AffiliateForm(c echo.Context) error {
// 	if c.Request().Method == "POST" {
// 		email := c.FormValue("email")
// 		messenger := c.FormValue("messenger")
// 		promotion := c.FormValue("promotion")
// 		agree := c.FormValue("agree")

// 		var errors []string
// 		if email == "" {
// 			errors = append(errors, "Email is required.")
// 		}
// 		if messenger == "" {
// 			errors = append(errors, "Messenger username is required.")
// 		}
// 		if promotion == "" {
// 			errors = append(errors, "Promotion details are required.")
// 		}
// 		if agree != "on" {
// 			errors = append(errors, "You must agree to the terms.")
// 		}

// 		if len(errors) > 0 {
// 			return views.AffiliateForm(errors, "").Render(c.Request().Context(), c.Response())
// 		}

// 		// Send to API
// 		app := api.AffiliateApplication{
// 			Email:     email,
// 			Messenger: messenger,
// 			Promotion: promotion,
// 		}
// 		if err := api.SendAffiliateApplication(app); err != nil {
// 			errors = append(errors, "Failed to submit application. Please try again later.")
// 			return views.AffiliateForm(errors, "").Render(c.Request().Context(), c.Response())
// 		}

// 		return views.AffiliateForm(nil, "Thank you for applying! We'll review your application soon.").Render(c.Request().Context(), c.Response())
// 	}
// 	return views.AffiliateForm(nil, "").Render(c.Request().Context(), c.Response())
// }

func BlogHandler(c echo.Context) error {
	posts, err := loadAllBlogPosts()
	if err != nil {
		return echo.NewHTTPError(500, "Failed to load blog posts")
	}

	// Filter out TWIM posts from regular blog
	regularPosts := []*views.BlogPostData{}
	for _, post := range posts {
		if !strings.HasPrefix(post.Slug, "twim-") {
			regularPosts = append(regularPosts, post)
		}
	}

	return render(c, views.Blog(regularPosts))
}

func TWIMHandler(c echo.Context) error {
	posts, err := loadAllBlogPosts()
	if err != nil {
		return echo.NewHTTPError(500, "Failed to load blog posts")
	}

	// Filter blog posts to only show TWIM articles
	twimPosts := []*views.BlogPostData{}
	for _, post := range posts {
		if strings.HasPrefix(post.Slug, "twim-") {
			post.IssueSlug = strings.Replace(post.Slug, "twim-", "issue-", 1)
			twimPosts = append(twimPosts, post)
		}
	}

	return render(c, views.TWIMIndex(twimPosts))
}

func TWIMPostHandler(c echo.Context) error {
	slug := c.Param("slug")

	var fileSlug string
	if strings.HasPrefix(slug, "issue-") {
		fileSlug = strings.Replace(slug, "issue-", "twim-", 1)
	} else {
		// Redirect old twim-N URLs to issue-N
		if strings.HasPrefix(slug, "twim-") {
			issueSlug := strings.Replace(slug, "twim-", "issue-", 1)
			return i18n.Redirect(c, http.StatusMovedPermanently, "/this-week-in-monero/"+issueSlug)
		}
		return i18n.Redirect(c, http.StatusMovedPermanently, "/this-week-in-monero")
	}

	post, err := loadBlogPost(fileSlug)
	if err != nil || post == nil {
		return i18n.Redirect(c, http.StatusMovedPermanently, "/this-week-in-monero")
	}

	return render(c, views.TWIMPost(post))
}

func BlogPostHandler(c echo.Context) error {
	slug := c.Param("slug")

	if retiredPosts[slug] {
		return GoneHandler(c)
	}

	// Redirect TWIM posts to new location
	if strings.HasPrefix(slug, "twim-") {
		return i18n.Redirect(c, http.StatusMovedPermanently, "/this-week-in-monero/"+slug)
	}

	post, err := loadBlogPost(slug)
	if err != nil || post == nil {
		return echo.NewHTTPError(404, "Blog post not found")
	}
	return render(c, views.BlogPost(post))
}

// retiredPosts are blog posts that have been permanently withdrawn. They return
// 410 Gone rather than 404 so search engines deindex them promptly.
var retiredPosts = map[string]bool{
	"no-kyc-is-the-only-way": true,
	"coinbase-hack":          true,
}

func TWIMRedirectHandler(c echo.Context) error {
	slug := c.Param("slug")

	if retiredPosts[slug] {
		return GoneHandler(c)
	}

	if strings.HasPrefix(slug, "twim-") {
		issueSlug := strings.Replace(slug, "twim-", "issue-", 1)
		return i18n.Redirect(c, http.StatusMovedPermanently, "/this-week-in-monero/"+issueSlug)
	}

	post, err := loadBlogPost(slug)
	if err != nil || post == nil {
		return echo.NewHTTPError(404, "Blog post not found")
	}
	return render(c, views.BlogPost(post))
}

func loadAllBlogPosts() ([]*views.BlogPostData, error) {
	var posts []*views.BlogPostData

	blogDir := "content/blog"
	entries, err := os.ReadDir(blogDir)
	if err != nil {
		return nil, err
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}

		slug := strings.TrimSuffix(entry.Name(), ".md")
		post, err := loadBlogPostFromFile(filepath.Join(blogDir, entry.Name()))
		if err != nil {
			continue
		}

		if post.Draft {
			continue
		}

		post.Slug = slug
		posts = append(posts, post)
	}

	sort.Slice(posts, func(i, j int) bool {
		dateI, errI := time.Parse("2006-01-02", posts[i].Date)
		dateJ, errJ := time.Parse("2006-01-02", posts[j].Date)

		if errI != nil || errJ != nil {
			return posts[i].Date > posts[j].Date
		}

		return dateI.After(dateJ)
	})

	return posts, nil
}

func TWIMRSSHandler(c echo.Context) error {
	c.Response().Header().Set(echo.HeaderContentType, "application/rss+xml")

	posts, err := loadAllBlogPosts()
	if err != nil {
		return err
	}

	var twimPosts []*views.BlogPostData
	for _, post := range posts {
		if strings.HasPrefix(post.Slug, "twim-") && !post.Draft {
			twimPosts = append(twimPosts, post)
		}
	}

	sort.Slice(twimPosts, func(i, j int) bool {
		dateI, errI := time.Parse("2006-01-02", twimPosts[i].Date)
		dateJ, errJ := time.Parse("2006-01-02", twimPosts[j].Date)

		if errI != nil || errJ != nil {
			return twimPosts[i].Date > twimPosts[j].Date
		}

		return dateI.After(dateJ)
	})

	if len(twimPosts) > 10 {
		twimPosts = twimPosts[:10]
	}

	rss := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom">
  <channel>
    <title>This Week In Monero - CypherGoat</title>
    <link>https://cyphergoat.com/this-week-in-monero</link>
    <description>Weekly insights and updates from the Monero ecosystem. Stay informed on the latest developments, news and analysis in the world of private digital currency.</description>
    <language>en-us</language>
    <managingEditor>recanman@cyphergoat.com (recanman)</managingEditor>
    <webMaster>support@cyphergoat.com (CypherGoat)</webMaster>
    <lastBuildDate>` + time.Now().Format(time.RFC1123Z) + `</lastBuildDate>
    <atom:link href="https://cyphergoat.com/this-week-in-monero/rss.xml" rel="self" type="application/rss+xml" />
    <image>
      <url>https://cyphergoat.com/static/icons/cg-notext-light.png</url>
      <title>This Week In Monero - CypherGoat</title>
      <link>https://cyphergoat.com/this-week-in-monero</link>
    </image>`

	for _, post := range twimPosts {
		issueSlug := strings.Replace(post.Slug, "twim-", "issue-", 1)
		itemURL := fmt.Sprintf("https://cyphergoat.com/this-week-in-monero/%s", issueSlug)

		description := post.Description
		if description == "" && len(post.HTMLContent) > 200 {
			description = post.HTMLContent[:200] + "..."
		}

		pubDate := post.Date
		if parsedDate, err := time.Parse("2006-01-02", post.Date); err == nil {
			pubDate = parsedDate.Format(time.RFC1123Z)
		}

		rss += fmt.Sprintf(`
    <item>
      <title>%s</title>
      <link>%s</link>
      <guid>%s</guid>
      <pubDate>%s</pubDate>
      <author>%s</author>
      <description><![CDATA[%s]]></description>
    </item>`,
			html.EscapeString(post.Title),
			itemURL,
			itemURL,
			pubDate,
			html.EscapeString(post.Author),
			description)
	}

	rss += `
  </channel>
</rss>`

	return c.String(http.StatusOK, rss)
}

func loadBlogPost(slug string) (*views.BlogPostData, error) {
	// Validate slug to ensure it's a simple filename without path traversal
	if strings.Contains(slug, "/") || strings.Contains(slug, "\\") || strings.Contains(slug, "..") {
		return nil, fmt.Errorf("invalid blog post slug")
	}

	validSlug := regexp.MustCompile(`^[a-zA-Z0-9_-]+$`).MatchString(slug)
	if !validSlug {
		return nil, fmt.Errorf("invalid blog post slug")
	}

	filename := filepath.Join("content/blog", slug+".md")
	post, err := loadBlogPostFromFile(filename)
	if err != nil {
		return nil, err
	}

	if post.Draft {
		return nil, fmt.Errorf("post is draft")
	}

	post.Slug = slug
	return post, nil
}

func loadBlogPostFromFile(filename string) (*views.BlogPostData, error) {
	content, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}

	parts := strings.Split(string(content), "---")
	if len(parts) < 3 {
		return nil, fmt.Errorf("invalid markdown format: missing frontmatter")
	}

	var post views.BlogPostData
	err = yaml.Unmarshal([]byte(parts[1]), &post)
	if err != nil {
		return nil, fmt.Errorf("failed to parse frontmatter: %w", err)
	}

	markdownContent := strings.TrimSpace(strings.Join(parts[2:], "---"))
	post.Content = markdownContent

	md := goldmark.New(
		goldmark.WithExtensions(
			extension.GFM,
			extension.Typographer,
		),
		goldmark.WithParserOptions(
			parser.WithAutoHeadingID(),
		),
		goldmark.WithRendererOptions(
			goldmarkhtml.WithUnsafe(), // Allow raw HTML in markdown
			goldmarkhtml.WithXHTML(),
		),
	)

	var buf strings.Builder
	err = md.Convert([]byte(markdownContent), &buf)
	if err != nil {
		return nil, fmt.Errorf("failed to convert markdown: %w", err)
	}
	post.HTMLContent = buf.String()

	return &post, nil
}

func ChallengeHandler(c echo.Context) error {
	data := views.FormData{
		Nonce: c.FormValue("nonce"),
		Email: c.FormValue("email"),
		Name:  c.FormValue("name"),
		Hp:    c.FormValue("hp_field"),
	}

	// Honeypot check
	if data.Hp != "" {
		return c.String(http.StatusBadRequest, "Bot detected")
	}

	c.Response().Header().Set(echo.HeaderContentType, echo.MIMETextHTMLCharsetUTF8)
	return render(c, views.JSChallenge(data))
}

func AffiliateLoginHandler(c echo.Context) error {
	if c.Request().Method == "POST" {
		username := c.FormValue("username")
		password := c.FormValue("password")

		var errors []string
		if !verifyCap(c.Request().Context(), c.FormValue("cap-token")) {
			errors = append(errors, "Captcha verification failed. Please try again.")
		}
		if username == "" {
			errors = append(errors, "Username is required.")
		}
		if password == "" {
			errors = append(errors, "Password is required.")
		}

		if len(errors) > 0 {
			return views.AffiliateLogin(errors, "", CapEndpoint()).Render(c.Request().Context(), c.Response())
		}

		token, err := api.LoginAffiliate(username, password)
		if err != nil {
			errors = append(errors, "Invalid credentials.")
			return views.AffiliateLogin(errors, "", CapEndpoint()).Render(c.Request().Context(), c.Response())
		}

		cookie := new(http.Cookie)
		cookie.Name = "affiliate_token"
		cookie.Value = token
		cookie.Path = "/"
		cookie.HttpOnly = true
		cookie.Secure = true
		cookie.MaxAge = 24 * 60 * 60 * 7 // 7 days
		c.SetCookie(cookie)

		return i18n.Redirect(c, http.StatusSeeOther, "/affiliate/dashboard")
	}
	return views.AffiliateLogin(nil, "", CapEndpoint()).Render(c.Request().Context(), c.Response())
}

func AffiliateRegisterHandler(c echo.Context) error {
	if c.Request().Method == "POST" {
		username := c.FormValue("username")
		email := c.FormValue("email")
		password := c.FormValue("password")
		confirmPassword := c.FormValue("confirm_password")

		var errors []string
		if !verifyCap(c.Request().Context(), c.FormValue("cap-token")) {
			errors = append(errors, "Captcha verification failed. Please try again.")
		}
		if username == "" {
			errors = append(errors, "Username is required.")
		}
		if email == "" {
			errors = append(errors, "Email is required.")
		}
		if password == "" {
			errors = append(errors, "Password is required.")
		}
		if confirmPassword != password {
			errors = append(errors, "Passwords do not match.")
		}
		if len(password) < 8 {
			errors = append(errors, "Password must be at least 8 characters long.")
		}

		if len(errors) > 0 {
			return views.AffiliateRegister(errors, "", "", CapEndpoint()).Render(c.Request().Context(), c.Response())
		}

		err := api.RegisterAffiliate(username, email, password, "")
		if err != nil {
			if strings.Contains(err.Error(), "404") {
				errors = append(errors, "Registration endpoint not available. Please contact support.")
			} else {
				errors = append(errors, "Registration failed: "+err.Error())
			}
			return views.AffiliateRegister(errors, "", "", CapEndpoint()).Render(c.Request().Context(), c.Response())
		}

		return views.AffiliateRegister(nil, "Registration successful! You can now log in.", "", CapEndpoint()).Render(c.Request().Context(), c.Response())
	}

	return views.AffiliateRegister(nil, "", "", CapEndpoint()).Render(c.Request().Context(), c.Response())
}

func AffiliateDashboardHandler(c echo.Context) error {
	cookie, err := c.Cookie("affiliate_token")
	if err != nil {
		return i18n.Redirect(c, http.StatusSeeOther, "/affiliate/login")
	}

	stats, err := api.GetAffiliateStats(cookie.Value)
	if err != nil {
		return i18n.Redirect(c, http.StatusSeeOther, "/affiliate/login")
	}

	return views.AffiliateDashboard(stats).Render(c.Request().Context(), c.Response())
}

func AffiliateLogoutHandler(c echo.Context) error {
	cookie := new(http.Cookie)
	cookie.Name = "affiliate_token"
	cookie.Value = ""
	cookie.Path = "/"
	cookie.MaxAge = -1
	c.SetCookie(cookie)

	return i18n.Redirect(c, http.StatusSeeOther, "/affiliate/login")
}

func AffiliatePayoutHandler(c echo.Context) error {
	cookie, err := c.Cookie("affiliate_token")
	if err != nil {
		return i18n.Redirect(c, http.StatusSeeOther, "/affiliate/login")
	}

	if c.Request().Method == "POST" {
		amountStr := c.FormValue("amount")

		var errors []string

		amount, err := strconv.ParseFloat(amountStr, 64)
		if err != nil || amount < 200.00 {
			errors = append(errors, "Minimum payout amount is $200.00")
		}

		payoutCurrency := c.FormValue("payout_currency")
		walletAddress := c.FormValue("wallet_address")

		if payoutCurrency != "USDC_SOL" && payoutCurrency != "XMR" {
			errors = append(errors, "Please select a valid payout currency")
		}

		if payoutCurrency == "USDC_SOL" {
			if len(walletAddress) < 32 || len(walletAddress) > 44 {
				errors = append(errors, "Invalid Solana address format (32-44 characters)")
			}
		} else if payoutCurrency == "XMR" {
			if len(walletAddress) < 95 || len(walletAddress) > 106 {
				errors = append(errors, "Invalid Monero address format (95-106 characters)")
			}
		}

		if len(errors) > 0 {
			stats, _ := api.GetAffiliateStats(cookie.Value)
			return views.AffiliatePayout(errors, "", stats).Render(c.Request().Context(), c.Response())
		}

		request := api.PayoutRequest{
			Amount:         amount,
			PayoutCurrency: payoutCurrency,
			WalletAddress:  walletAddress,
		}

		_, err = api.RequestPayout(cookie.Value, request)
		if err != nil {
			errors = append(errors, "Payout request failed: "+err.Error())
			stats, _ := api.GetAffiliateStats(cookie.Value)
			return views.AffiliatePayout(errors, "", stats).Render(c.Request().Context(), c.Response())
		}

		stats, _ := api.GetAffiliateStats(cookie.Value)
		return views.AffiliatePayout(nil, "Payout request submitted successfully!", stats).Render(c.Request().Context(), c.Response())
	}

	stats, err := api.GetAffiliateStats(cookie.Value)
	if err != nil {
		return i18n.Redirect(c, http.StatusSeeOther, "/affiliate/login")
	}

	return views.AffiliatePayout(nil, "", stats).Render(c.Request().Context(), c.Response())
}

func AffiliatePayoutHistoryHandler(c echo.Context) error {
	cookie, err := c.Cookie("affiliate_token")
	if err != nil {
		return i18n.Redirect(c, http.StatusSeeOther, "/affiliate/login")
	}

	history, err := api.GetPayoutHistory(cookie.Value)
	if err != nil {
		return c.String(http.StatusInternalServerError, "Failed to load payout history")
	}

	return views.AffiliatePayoutHistory(history).Render(c.Request().Context(), c.Response())
}

func TransactionReceiptGenerator(tx api.Transaction) ([]byte, error) {
	pdf := gofpdf.New("P", "mm", "A4", "")
	pdf.AddPage()

	// Header
	pdf.SetFont("Arial", "B", 24)
	pdf.SetTextColor(30, 30, 30)
	pdf.Cell(0, 12, "TRANSACTION RECEIPT")
	pdf.Ln(12)

	pdf.SetFont("Arial", "", 12)
	pdf.SetTextColor(100, 100, 100)
	pdf.Cell(0, 6, "CypherGoat - Non-Custodial Exchange Aggregator")
	pdf.Ln(4)

	pdf.SetFont("Arial", "", 10)
	pdf.SetTextColor(120, 120, 120)
	pdf.Cell(0, 5, "cyphergoat.com")
	pdf.Ln(10)

	// Horizontal line
	pdf.SetDrawColor(180, 180, 180)
	pdf.SetLineWidth(0.5)
	pdf.Line(10, pdf.GetY(), 200, pdf.GetY())
	pdf.Ln(8)

	// Transaction details
	pdf.SetFont("Arial", "B", 11)
	pdf.SetTextColor(60, 60, 60)
	pdf.Cell(55, 7, "Transaction ID:")
	pdf.SetFont("Arial", "", 11)
	pdf.SetTextColor(80, 80, 80)
	pdf.Cell(0, 7, tx.CGID)
	pdf.Ln(7)

	pdf.SetFont("Arial", "B", 11)
	pdf.SetTextColor(60, 60, 60)
	pdf.Cell(55, 7, "Exchange Used:")
	pdf.SetFont("Arial", "", 11)
	pdf.SetTextColor(80, 80, 80)
	pdf.Cell(0, 7, tx.Provider)
	pdf.Ln(7)

	pdf.SetFont("Arial", "B", 11)
	pdf.SetTextColor(60, 60, 60)
	pdf.Cell(55, 7, "Date:")
	pdf.SetFont("Arial", "", 11)
	pdf.SetTextColor(80, 80, 80)
	dateStr := "N/A"
	if !tx.CreatedAt.IsZero() {
		dateStr = tx.CreatedAt.Format("January 2, 2006 15:04 MST")
	}
	pdf.Cell(0, 7, dateStr)
	pdf.Ln(7)

	pdf.SetFont("Arial", "B", 11)
	pdf.SetTextColor(60, 60, 60)
	pdf.Cell(55, 7, "Status:")
	pdf.SetFont("Arial", "B", 11)
	statusText := strings.ToUpper(tx.Status)
	if statusText == "" {
		statusText = "COMPLETED"
	}
	pdf.SetTextColor(34, 139, 34)
	pdf.Cell(0, 7, statusText)
	pdf.Ln(12)

	// Transaction summary
	pdf.SetFont("Arial", "B", 14)
	pdf.SetTextColor(30, 30, 30)
	pdf.Cell(0, 8, "Transaction Summary")
	pdf.Ln(10)

	// Amounts sent/received
	pdf.SetFont("Arial", "B", 11)
	pdf.SetTextColor(60, 60, 60)
	pdf.Cell(55, 7, "Amount Sent:")
	pdf.SetFont("Arial", "", 11)
	pdf.SetTextColor(80, 80, 80)
	sendAmount := fmt.Sprintf("%.8f %s", tx.SendAmount, strings.ToUpper(tx.Coin1))
	pdf.Cell(0, 7, sendAmount)
	pdf.Ln(6)

	if tx.Network1 != "" {
		pdf.SetFont("Arial", "I", 10)
		pdf.SetTextColor(120, 120, 120)
		pdf.Cell(55, 5, "")
		pdf.Cell(0, 5, "via "+strings.ToUpper(tx.Network1)+" network")
		pdf.Ln(6)
	}

	pdf.SetFont("Arial", "B", 11)
	pdf.SetTextColor(60, 60, 60)
	pdf.Cell(55, 7, "Amount Received:")
	pdf.SetFont("Arial", "", 11)
	pdf.SetTextColor(80, 80, 80)
	receiveText := fmt.Sprintf("%.8f %s", tx.ReceiveAmount, strings.ToUpper(tx.Coin2))
	pdf.Cell(0, 7, receiveText)
	pdf.Ln(6)

	if tx.Network2 != "" {
		pdf.SetFont("Arial", "I", 10)
		pdf.SetTextColor(120, 120, 120)
		pdf.Cell(55, 5, "")
		pdf.Cell(0, 5, "via "+strings.ToUpper(tx.Network2)+" network")
		pdf.Ln(6)
	}

	if tx.IsPayment || tx.FixedRate {
		pdf.SetFont("Arial", "I", 10)
		pdf.SetTextColor(100, 100, 100)
		pdf.Cell(55, 5, "")
		pdf.Cell(0, 5, "Fixed rate transaction")
		pdf.Ln(5)
	}

	pdf.Ln(10)

	// Deposit address if exists
	if tx.Address != "" {
		pdf.SetFont("Arial", "B", 11)
		pdf.SetTextColor(60, 60, 60)
		pdf.Cell(0, 7, "Deposit Address Used:")
		pdf.Ln(6)

		pdf.SetFont("Courier", "", 9)
		pdf.SetTextColor(80, 80, 80)
		pdf.MultiCell(0, 5, tx.Address, "", "L", false)
		pdf.Ln(5)
	}

	// Memo if exists
	if tx.Memo != "" {
		pdf.SetFont("Arial", "B", 11)
		pdf.SetTextColor(60, 60, 60)
		pdf.Cell(0, 7, "Memo/Tag:")
		pdf.Ln(6)

		pdf.SetFont("Courier", "", 10)
		pdf.SetTextColor(80, 80, 80)
		pdf.MultiCell(0, 5, tx.Memo, "", "L", false)
		pdf.Ln(5)
	}

	// Exchange link if exists
	if tx.Track != "" && strings.ToLower(tx.Provider) != "thorchain" {
		pdf.SetFont("Arial", "B", 11)
		pdf.SetTextColor(60, 60, 60)
		pdf.Cell(0, 7, "Exchange Reference:")
		pdf.Ln(6)

		pdf.SetFont("Arial", "", 9)
		pdf.SetTextColor(0, 102, 204)
		pdf.CellFormat(0, 5, tx.Track, "", 0, "", false, 0, tx.Track)
	}

	// Generate PDF bytes
	var buf bytes.Buffer
	err := pdf.Output(&buf)
	if err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

func DownloadReceiptHandler(c echo.Context) error {
	txID := c.Param("id")

	err, transaction := api.GetTransactionFromAPI(txID)
	if err != nil {
		return c.String(http.StatusNotFound, "Transaction not found")
	}

	if !transaction.Done {
		return c.String(http.StatusForbidden, "Receipt is only available after the transaction has completed")
	}

	pdfBytes, err := TransactionReceiptGenerator(transaction)
	if err != nil {
		return c.String(http.StatusInternalServerError, "Failed to generate receipt")
	}

	filename := fmt.Sprintf("cyphergoat-receipt-%s.pdf", txID)

	c.Response().Header().Set("Content-Type", "application/pdf")
	c.Response().Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%s", filename))
	c.Response().Header().Set("Content-Length", fmt.Sprintf("%d", len(pdfBytes)))

	return c.Blob(http.StatusOK, "application/pdf", pdfBytes)
}

func loadAllGuidePosts() ([]*views.BlogPostData, error) {
	var posts []*views.BlogPostData

	guidesDir := "content/blog/guides"
	entries, err := os.ReadDir(guidesDir)
	if err != nil {
		return nil, err
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}

		slug := strings.TrimSuffix(entry.Name(), ".md")
		post, err := loadBlogPostFromFile(filepath.Join(guidesDir, entry.Name()))
		if err != nil {
			continue
		}

		if post.Draft {
			continue
		}

		post.Slug = slug
		post.IssueSlug = slug
		posts = append(posts, post)
	}

	sort.Slice(posts, func(i, j int) bool {
		dateI, errI := time.Parse("2006-01-02", posts[i].Date)
		dateJ, errJ := time.Parse("2006-01-02", posts[j].Date)
		if errI != nil || errJ != nil {
			return posts[i].Date > posts[j].Date
		}
		return dateI.After(dateJ)
	})

	return posts, nil
}

func loadGuidePost(slug string) (*views.BlogPostData, error) {
	if strings.Contains(slug, "/") || strings.Contains(slug, "\\") || strings.Contains(slug, "..") {
		return nil, fmt.Errorf("invalid guide slug")
	}

	validSlug := regexp.MustCompile(`^[a-zA-Z0-9_-]+$`).MatchString(slug)
	if !validSlug {
		return nil, fmt.Errorf("invalid guide slug")
	}

	filename := filepath.Join("content/blog/guides", slug+".md")
	post, err := loadBlogPostFromFile(filename)
	if err != nil {
		return nil, err
	}

	if post.Draft {
		return nil, fmt.Errorf("post is draft")
	}

	post.Slug = slug
	post.IssueSlug = slug
	return post, nil
}

func GuidesIndexHandler(c echo.Context) error {
	posts, err := loadAllGuidePosts()
	if err != nil {
		posts = []*views.BlogPostData{}
	}
	return render(c, views.GuidesIndex(posts))
}

func GuidesPostHandler(c echo.Context) error {
	slug := c.Param("slug")

	post, err := loadGuidePost(slug)
	if err != nil || post == nil {
		return i18n.Redirect(c, http.StatusMovedPermanently, "/guides")
	}

	return render(c, views.GuidesPost(post))
}

func GuidesRSSHandler(c echo.Context) error {
	guidesPosts, err := loadAllGuidePosts()
	if err != nil {
		guidesPosts = []*views.BlogPostData{}
	}

	rss := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom">
  <channel>
    <title>Guides - CypherGoat</title>
    <link>https://cyphergoat.com/guides</link>
    <description>In-depth guides on privacy, security, and using Monero and related tools effectively.</description>
    <language>en-us</language>
    <managingEditor>support@cyphergoat.com (CypherGoat)</managingEditor>
    <webMaster>support@cyphergoat.com (CypherGoat)</webMaster>
    <lastBuildDate>` + time.Now().Format(time.RFC1123Z) + `</lastBuildDate>
    <atom:link href="https://cyphergoat.com/guides/rss.xml" rel="self" type="application/rss+xml" />
    <image>
      <url>https://cyphergoat.com/static/icons/cg-notext-light.png</url>
      <title>Guides - CypherGoat</title>
      <link>https://cyphergoat.com/guides</link>
    </image>`

	for _, post := range guidesPosts {
		itemURL := fmt.Sprintf("https://cyphergoat.com/guides/%s", post.IssueSlug)

		description := post.Description
		if description == "" && len(post.HTMLContent) > 200 {
			description = post.HTMLContent[:200] + "..."
		}

		pubDate := post.Date

		rss += `
    <item>
      <title>` + post.Title + `</title>
      <link>` + itemURL + `</link>
      <description><![CDATA[` + description + `]]></description>
      <pubDate>` + pubDate + `</pubDate>
      <guid>` + itemURL + `</guid>
    </item>`
	}

	rss += `
  </channel>
</rss>`

	return c.Blob(http.StatusOK, "application/rss+xml; charset=utf-8", []byte(rss))
}

// TrackHandler lets people look a swap up by its CypherGoat ID.
// GET /track shows the form; GET /track?id=X redirects to /transaction/X.
func TrackHandler(c echo.Context) error {
	id := strings.TrimSpace(c.QueryParam("id"))
	if id == "" {
		if _, ok := c.QueryParams()["id"]; ok {
			return views.TrackPage("Enter your CypherGoat ID.", "").Render(c.Request().Context(), c.Response())
		}
		return views.TrackPage("", "").Render(c.Request().Context(), c.Response())
	}
	if len(id) > 128 || !isTrackID(id) {
		return views.TrackPage("That doesn't look like a CypherGoat ID. Check for extra spaces or missing characters.", id).Render(c.Request().Context(), c.Response())
	}
	return i18n.Redirect(c, http.StatusSeeOther, "/transaction/"+url.PathEscape(id))
}

func isTrackID(s string) bool {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}
