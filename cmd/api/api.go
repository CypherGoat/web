// Copyright (C) 2025 CypherGoat

// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.

// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.

// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <http://www.gnu.org/licenses/>.

package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

var URL = getEnv("CYPHERGOAT_API_URL", "https://api.cyphergoat.com")

var API_KEY = getEnv("CYPHERGOAT_API_KEY", "")

var ProURL = getEnv("PRO_URL", "https://pro.cyphergoat.com")

var LargeTradeAPIKey = getEnv("LARGE_TRADE_API_KEY", "")

// defaultLargeTradeThresholdUSD is used when LARGE_TRADE_THRESHOLD_USD is
// unset or invalid.
const defaultLargeTradeThresholdUSD = 15000

// ErrFixedUnavailable means fixed-rate was asked for but the API did not
// confirm it. Its text is matched by static/js/swap.js.
var ErrFixedUnavailable = errors.New("fixed-rate swaps are not available right now")

func getEnv(key, defaultValue string) string {
	value := os.Getenv(key)
	if value == "" {
		return defaultValue
	}
	return value
}

// LargeTradeThresholdUSD mirrors the threshold enforced by Pro
// (pro/db.LargeTradeThresholdUSD) - kept here too so web can skip the
// invite request entirely for trades that obviously won't qualify. It's
// configurable via LARGE_TRADE_THRESHOLD_USD so both services can be kept
// in sync without a redeploy.
func LargeTradeThresholdUSD() float64 {
	if v := os.Getenv("LARGE_TRADE_THRESHOLD_USD"); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			return n
		}
	}
	return defaultLargeTradeThresholdUSD
}

type Estimates struct {
	Results         []Estimate
	Min             float64
	TradeValue_fiat float64
	TradeValue_btc  float64
	CGSinStable     bool `json:"CGSinStable"`
	EstimateId      int  `json:"estimateId,omitempty"`
	// Fixed is true when these are fixed-rate quotes (?fixed=true): each
	// amount is locked by the exchange when the swap is created.
	Fixed bool `json:"-"`
	// Set by the web layer for template use.
	Coin1    string
	Coin2    string
	Amount   float64
	Network1 string
	Network2 string
}

type SplitPart struct {
	Exchange      string  `json:"exchange"`
	SendAmount    float64 `json:"send_amount"`
	ReceiveAmount float64 `json:"receive_amount"`
}

type SplitSuggestion struct {
	Part1          SplitPart `json:"part1"`
	Part2          SplitPart `json:"part2"`
	TotalReceive   float64   `json:"total_receive"`
	ImprovementPct float64   `json:"improvement_pct"`
	Forced         bool      `json:"forced"`
}

type SplitTransaction struct {
	Transaction1 Transaction
	Transaction2 Transaction
}

type Estimate struct {
	ExchangeName    string  `json:"Exchange"`
	ReceiveAmount   float64 `json:"Amount"`
	MinAmount       float64 `json:"MinAmount"`
	Network1        string
	Network2        string
	Coin1           string
	Coin2           string
	SendAmount      float64
	Address         string
	ImageURL        string
	NoTextURL       string
	KYCScore        int `json:"KYCScore"`
	Log             bool
	CGShield        bool `json:"CGShield,omitempty"`
	CoveragePercent float64
	CGSAmount       string
	Blocked         bool `json:"blocked"`
	SafeRouteOK     bool `json:"SafeRouteOK"`
	SafeRouteScore  int  `json:"SafeRouteScore"`
}

type Info struct {
	IP        string
	UserAgent string
	LangList  string
}

type TransactionResponse struct {
	Transaction Transaction `json:"transaction"`
}
type Transaction struct {
	Coin1    string `json:"Coin1,omitempty"`
	Coin2    string `json:"Coin2,omitempty"`
	Network1 string `json:"Network1,omitempty"`
	Network2 string `json:"Network2,omitempty"`
	Address  string `json:"Address,omitempty"`
	// DestinationAddress is the customer's payout address (Address above is
	// the provider's deposit address).
	DestinationAddress string  `json:"DestinationAddress,omitempty"`
	EstimateAmount     float64 `json:"EstimateAmount,omitempty"`
	ReceiveAmount      float64 `json:"ReceiveAmount,omitempty"`
	Provider           string  `json:"Provider,omitempty"`
	Id                 string  `json:"Id,omitempty"`
	SendAmount         float64 `json:"SendAmount,omitempty"`
	// VerifiedSendAmount is SendAmount scaled to what the exchange reports
	// actually receiving; only set on completed trades, 0 when unverifiable.
	// SendAmount is just what was requested, so anything that rewards trade
	// size must use this instead.
	VerifiedSendAmount float64   `json:"VerifiedSendAmount,omitempty"`
	Track              string    `json:"Track,omitempty"`
	Status             string    `json:"Status,omitempty"`
	KYC                string    `json:"KYC,omitempty"`
	Token              string    `json:"Token,omitempty"`
	Done               bool      `json:"Done,omitempty"`
	CGID               string    `json:"CGID,omitempty"`
	CreatedAt          time.Time `json:"createdAt"`
	Affiliate          string    `json:"Affiliate,omitempty"`
	Memo               string    `json:"Memo,omitempty"`
	IsPayment          bool      `json:"payment,omitempty"`
	EstimateId         int       `json:"estimateId,omitempty"`
	// BridgeLeg is 1 or 2 for a leg of a Private Route trade (0 otherwise);
	// BridgePeer is the other leg's CGID. Leg 2 is funded by leg 1, so it
	// must never be shown as something to deposit into.
	BridgeLeg  int    `json:"BridgeLeg,omitempty"`
	BridgePeer string `json:"BridgePeer,omitempty"`
	// FixedRate marks a forward swap created at a fixed rate: ReceiveAmount
	// is locked for SendAmount. Payment trades are fixed too but keep this
	// false; check IsPayment as well.
	FixedRate bool `json:"FixedRate,omitempty"`
}

func SendRequest(url string) ([]byte, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Add("Authorization", "Bearer "+API_KEY)

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var responseMap map[string]interface{}
	err = json.Unmarshal(data, &responseMap)
	if err != nil {
		return nil, err
	}

	if errStr, ok := responseMap["error"].(string); ok {
		return nil, fmt.Errorf("%s", errStr)
	}

	return data, nil
}

// FetchEstimateFromAPI fetches floating-rate quotes, or with fixed only the
// providers that can lock a rate.
func FetchEstimateFromAPI(coin1, coin2 string, amount float64, best bool, network1, network2 string, fixed bool) (Estimates, error) {
	url := fmt.Sprintf("%s/estimate?coin1=%s&coin2=%s&amount=%f&network1=%s&network2=%s&best=%t&fixed=%t", URL, coin1, coin2, amount, network1, network2, best, fixed)

	data, err := SendRequest(url)
	if err != nil {
		return Estimates{}, err
	}

	var responseMap map[string]interface{}
	err = json.Unmarshal(data, &responseMap)
	if err != nil {
		return Estimates{}, err
	}

	if errStr, ok := responseMap["error"].(string); ok {
		return Estimates{}, fmt.Errorf("%s", errStr)
	}

	type ApiResponse struct {
		Rates Estimates `json:"rates"`
		Fixed bool      `json:"fixed"`
	}

	var result ApiResponse
	err = json.Unmarshal(data, &result)
	if err != nil {
		return Estimates{}, err
	}

	// An API without fixed-rate support ignores the parameter and returns
	// floating quotes; never show those as fixed.
	if fixed && !result.Fixed {
		return Estimates{}, ErrFixedUnavailable
	}
	result.Rates.Fixed = result.Fixed
	sort.Slice(result.Rates.Results, func(i, j int) bool {
		return result.Rates.Results[i].ReceiveAmount > result.Rates.Results[j].ReceiveAmount
	})

	for i := range result.Rates.Results {
		result.Rates.Results[i].Coin1 = coin1
		result.Rates.Results[i].Coin2 = coin2
		result.Rates.Results[i].SendAmount = amount
		result.Rates.Results[i].Network1 = network1
		result.Rates.Results[i].Network2 = network2
	}

	return result.Rates, nil
}

func FetchPaymentEstimateFromAPI(coin1, coin2 string, amount float64, network1, network2 string) (Estimates, error) {
	url := fmt.Sprintf("%s/payments/estimate?coin1=%s&coin2=%s&amount=%f&network1=%s&network2=%s&best=false", URL, coin1, coin2, amount, network1, network2)

	data, err := SendRequest(url)
	if err != nil {
		return Estimates{}, err
	}

	var responseMap map[string]interface{}
	err = json.Unmarshal(data, &responseMap)
	if err != nil {
		return Estimates{}, err
	}

	if errStr, ok := responseMap["error"].(string); ok {
		return Estimates{}, fmt.Errorf("%s", errStr)
	}

	type ApiResponse struct {
		Rates Estimates `json:"rates"`
	}

	var result ApiResponse
	err = json.Unmarshal(data, &result)
	if err != nil {
		return Estimates{}, err
	}

	// Sort by lowest send amount (best deal for user in payment mode)
	sort.Slice(result.Rates.Results, func(i, j int) bool {
		return result.Rates.Results[i].ReceiveAmount < result.Rates.Results[j].ReceiveAmount
	})

	for i := range result.Rates.Results {
		sendAmountFromAPI := result.Rates.Results[i].ReceiveAmount

		result.Rates.Results[i].Coin1 = coin1
		result.Rates.Results[i].Coin2 = coin2
		result.Rates.Results[i].SendAmount = sendAmountFromAPI
		result.Rates.Results[i].ReceiveAmount = amount
		result.Rates.Results[i].Network1 = network1
		result.Rates.Results[i].Network2 = network2
	}

	return result.Rates, nil
}

// CreateTradeFromAPI creates a forward swap. With fixed the API creates a
// fixed-rate order and fails rather than fall back to a floating one.
func CreateTradeFromAPI(coin1, coin2 string, amount float64, address, partner string, network1, network2, affiliate string, info Info, source string, estimateId int, fixed bool) (error, Transaction) {
	params := url.Values{}
	params.Add("coin1", coin1)
	params.Add("coin2", coin2)
	params.Add("amount", fmt.Sprintf("%f", amount))
	params.Add("partner", partner)
	params.Add("address", address)
	params.Add("network1", network1)
	params.Add("network2", network2)
	params.Add("affiliate", affiliate)
	params.Add("ip", info.IP)
	params.Add("useragent", info.UserAgent)
	params.Add("lang", info.LangList)

	params.Add("source", source)
	if fixed {
		params.Add("fixed", "true")
	}

	if estimateId > 0 {
		params.Add("estimateid", fmt.Sprintf("%d", estimateId))
	}

	requestURL := fmt.Sprintf("%s/swap?%s", URL, params.Encode())

	data, err := SendRequest(requestURL)
	if err != nil {
		return err, Transaction{}
	}

	var result TransactionResponse
	err = json.Unmarshal([]byte(data), &result)
	if err != nil {
		fmt.Println("Error unmarshalling JSON:", err)
		return err, Transaction{}
	}

	transaction := result.Transaction

	transaction.Coin1 = coin1
	transaction.Coin2 = coin2
	transaction.Network1 = network1
	transaction.Network2 = network2
	transaction.IsPayment = false
	// Only the API's word counts: an API without fixed-rate support would
	// have ignored the parameter and created a floating order.
	if fixed && !transaction.FixedRate {
		return ErrFixedUnavailable, Transaction{}
	}

	// In swap mode, 'amount' is what user wants to send
	if transaction.SendAmount == 0 || transaction.SendAmount == 1.0 {
		transaction.SendAmount = amount
	}

	if transaction.ReceiveAmount == 0 && transaction.EstimateAmount > 0 {
		transaction.ReceiveAmount = transaction.EstimateAmount
	}

	return nil, transaction
}

func CreatePaymentFromAPI(coin1, coin2 string, amount float64, address, partner string, network1, network2, affiliate string, info Info, source string, estimateId int) (error, Transaction) {
	params := url.Values{}
	params.Add("coin1", coin1)
	params.Add("coin2", coin2)
	params.Add("amount", fmt.Sprintf("%f", amount))
	params.Add("partner", partner)
	params.Add("address", address)
	params.Add("network1", network1)
	params.Add("network2", network2)
	params.Add("affiliate", affiliate)
	params.Add("ip", info.IP)
	params.Add("useragent", info.UserAgent)
	params.Add("lang", info.LangList)
	if estimateId > 0 {
		params.Add("estimateid", fmt.Sprintf("%d", estimateId))
	}

	params.Add("source", source)

	requestURL := fmt.Sprintf("%s/payments/create?%s", URL, params.Encode())

	data, err := SendRequest(requestURL)
	if err != nil {
		return err, Transaction{}
	}

	var result TransactionResponse
	err = json.Unmarshal([]byte(data), &result)
	if err != nil {
		fmt.Println("Error unmarshalling JSON:", err)
		return err, Transaction{}
	}

	transaction := result.Transaction

	transaction.Coin1 = coin1
	transaction.Coin2 = coin2
	transaction.Network1 = network1
	transaction.Network2 = network2
	transaction.IsPayment = true

	if transaction.ReceiveAmount == 0 {
		transaction.ReceiveAmount = amount
	}

	return nil, transaction
}

func CreateQuickPaymentFromAPI(coin1, coin2 string, amount float64, address, network1, network2, affiliate string, info Info, source string) (error, Transaction) {
	params := url.Values{}
	params.Add("coin1", coin1)
	params.Add("coin2", coin2)
	params.Add("amount", fmt.Sprintf("%f", amount))
	params.Add("address", address)
	params.Add("network1", network1)
	params.Add("network2", network2)
	params.Add("affiliate", affiliate)
	params.Add("ip", info.IP)
	params.Add("useragent", info.UserAgent)
	params.Add("lang", info.LangList)

	params.Add("source", source)

	requestURL := fmt.Sprintf("%s/payments/quick?%s", URL, params.Encode())

	data, err := SendRequest(requestURL)
	if err != nil {
		return err, Transaction{}
	}

	var result TransactionResponse
	err = json.Unmarshal([]byte(data), &result)
	if err != nil {
		fmt.Println("Error unmarshalling JSON:", err)
		return err, Transaction{}
	}

	transaction := result.Transaction

	transaction.Coin1 = coin1
	transaction.Coin2 = coin2
	transaction.Network1 = network1
	transaction.Network2 = network2
	transaction.IsPayment = true

	if transaction.ReceiveAmount == 0 {
		transaction.ReceiveAmount = amount
	}

	return nil, transaction
}

// FetchSplitEstimatesFromAPI returns both the all-exchange and KYC-0 splits
// from a single API request (one batch of exchange fetches on the server).
func FetchSplitEstimatesFromAPI(coin1, coin2 string, amount float64, network1, network2 string, force bool) (rateSplit *SplitSuggestion, kycSplit *SplitSuggestion, err error) {
	reqURL := fmt.Sprintf("%s/split/estimate?coin1=%s&coin2=%s&amount=%f&network1=%s&network2=%s&force=%t",
		URL, coin1, coin2, amount, network1, network2, force)

	data, fetchErr := SendRequest(reqURL)
	if fetchErr != nil {
		return nil, nil, fetchErr
	}

	var result struct {
		Rate *SplitSuggestion `json:"rate"`
		KYC0 *SplitSuggestion `json:"kyc0"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, nil, err
	}
	return result.Rate, result.KYC0, nil
}

// SplitTradeResult holds the outcome of a split trade creation. One or both
// legs may have failed; check Leg1Error/Leg2Error to determine partial failure.
type SplitTradeResult struct {
	Transaction1 Transaction
	Transaction2 Transaction
	Leg1Error    string
	Leg2Error    string
}

func CreateSplitTradeFromAPI(coin1, coin2, network1, network2, partner1, partner2 string, amount1, amount2 float64, address, affiliate string, info Info, source string, estimateId int) (*SplitTradeResult, error) {
	params := url.Values{}
	params.Add("coin1", coin1)
	params.Add("coin2", coin2)
	params.Add("network1", network1)
	params.Add("network2", network2)
	params.Add("amount1", strconv.FormatFloat(amount1, 'f', -1, 64))
	params.Add("amount2", strconv.FormatFloat(amount2, 'f', -1, 64))
	params.Add("partner1", partner1)
	params.Add("partner2", partner2)
	params.Add("address", address)
	params.Add("affiliate", affiliate)
	params.Add("ip", info.IP)
	params.Add("useragent", info.UserAgent)
	params.Add("lang", info.LangList)
	params.Add("source", source)
	if estimateId > 0 {
		params.Add("estimateid", fmt.Sprintf("%d", estimateId))
	}

	reqURL := fmt.Sprintf("%s/swap/split?%s", URL, params.Encode())
	data, err := SendRequest(reqURL)
	if err != nil {
		return nil, err
	}

	var raw struct {
		Transaction1 Transaction `json:"transaction1"`
		Transaction2 Transaction `json:"transaction2"`
		Leg1Error    string      `json:"leg1_error"`
		Leg2Error    string      `json:"leg2_error"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}

	t1 := raw.Transaction1
	t1.Coin1 = coin1
	t1.Coin2 = coin2
	t1.Network1 = network1
	t1.Network2 = network2
	if t1.SendAmount == 0 {
		t1.SendAmount = amount1
	}

	t2 := raw.Transaction2
	t2.Coin1 = coin1
	t2.Coin2 = coin2
	t2.Network1 = network1
	t2.Network2 = network2
	if t2.SendAmount == 0 {
		t2.SendAmount = amount2
	}

	return &SplitTradeResult{
		Transaction1: t1,
		Transaction2: t2,
		Leg1Error:    raw.Leg1Error,
		Leg2Error:    raw.Leg2Error,
	}, nil
}

// BridgeLeg describes one hop of a Private Route (Bridge) trade.
type BridgeLeg struct {
	Exchange      string  `json:"exchange"`
	Coin1         string  `json:"coin1"`
	Coin2         string  `json:"coin2"`
	SendAmount    float64 `json:"send_amount"`
	ReceiveAmount float64 `json:"receive_amount"`
}

// BridgeQuote is the combined estimate for a coin1 -> XMR -> coin2 route.
type BridgeQuote struct {
	Leg1             BridgeLeg `json:"leg1"`
	Leg2             BridgeLeg `json:"leg2"`
	EstimatedReceive float64   `json:"estimated_receive"`

	// Display-only, set by the web handler: the stricter KYC score of the
	// two legs' exchanges, and whether either one logs the user's IP.
	KYCScore int  `json:"-"`
	Log      bool `json:"-"`
}

// FetchBridgeEstimateFromAPI returns the best two-leg Private Route quote
// for coin1 -> XMR -> coin2.
func FetchBridgeEstimateFromAPI(coin1, coin2, network1, network2 string, amount float64) (*BridgeQuote, error) {
	reqURL := fmt.Sprintf("%s/bridge/estimate?coin1=%s&coin2=%s&amount=%f&network1=%s&network2=%s",
		URL, coin1, coin2, amount, network1, network2)

	data, err := SendRequest(reqURL)
	if err != nil {
		return nil, err
	}

	var result struct {
		Bridge *BridgeQuote `json:"bridge"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	return result.Bridge, nil
}

// BridgeTradeResult holds the outcome of a Private Route trade creation.
type BridgeTradeResult struct {
	Transaction1  Transaction
	Transaction2  Transaction
	BridgeGroupID string
}

// CreateBridgeTradeFromAPI creates a Private Route trade: coin1 -> XMR ->
// coin2 across two exchanges. partner1/partner2 pin each leg to the
// exchanges the user was quoted.
func CreateBridgeTradeFromAPI(coin1, coin2, network1, network2, address string, amount float64, affiliate, partner1, partner2, source string, info Info) (*BridgeTradeResult, error) {
	params := url.Values{}
	params.Add("coin1", coin1)
	params.Add("coin2", coin2)
	params.Add("network1", network1)
	params.Add("network2", network2)
	params.Add("amount", strconv.FormatFloat(amount, 'f', -1, 64))
	params.Add("address", address)
	params.Add("partner1", partner1)
	params.Add("partner2", partner2)
	params.Add("affiliate", affiliate)
	params.Add("ip", info.IP)
	params.Add("useragent", info.UserAgent)
	params.Add("lang", info.LangList)
	params.Add("source", source)

	reqURL := fmt.Sprintf("%s/swap/bridge?%s", URL, params.Encode())
	data, err := SendRequest(reqURL)
	if err != nil {
		return nil, err
	}

	var raw struct {
		Transaction1  Transaction `json:"transaction1"`
		Transaction2  Transaction `json:"transaction2"`
		BridgeGroupID string      `json:"bridge_group_id"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}

	// Backfill the pair for each leg: not every exchange integration sets it.
	t1 := raw.Transaction1
	if t1.Coin1 == "" {
		t1.Coin1, t1.Network1 = coin1, network1
	}
	if t1.Coin2 == "" {
		t1.Coin2, t1.Network2 = "xmr", "xmr"
	}
	if t1.SendAmount == 0 {
		t1.SendAmount = amount
	}

	t2 := raw.Transaction2
	if t2.Coin1 == "" {
		t2.Coin1, t2.Network1 = "xmr", "xmr"
	}
	if t2.Coin2 == "" {
		t2.Coin2, t2.Network2 = coin2, network2
	}

	return &BridgeTradeResult{
		Transaction1:  t1,
		Transaction2:  t2,
		BridgeGroupID: raw.BridgeGroupID,
	}, nil
}

func TrackTxFromAPI(t Transaction) (error, Transaction) {
	url := fmt.Sprintf("%s/transaction?provider=%s&id=%s", URL, strings.ToLower(t.Provider), t.Id)
	data, err := SendRequest(url)
	if err != nil {
		return err, t
	}

	var responseMap map[string]interface{}
	err = json.Unmarshal(data, &responseMap)
	if err != nil {
		return err, t
	}

	status, ok := responseMap["status"].(string)
	if !ok {
		return fmt.Errorf("status field is missing or not a string"), Transaction{}

	}
	t.Status = status

	return nil, t

}

func GetTransactionFromAPI(id string) (error, Transaction) {
	url := fmt.Sprintf("%s/transaction?id=%s", URL, id)
	data, err := SendRequest(url)
	if err != nil {
		return err, Transaction{}
	}

	var result map[string]Transaction
	err = json.Unmarshal(data, &result)
	if err != nil {
		return err, Transaction{}
	}

	transaction := result["transaction"]

	fmt.Printf("Raw transaction from API: %+v\n", transaction)

	if transaction.ReceiveAmount == 0 && transaction.EstimateAmount > 0 {
		transaction.ReceiveAmount = transaction.EstimateAmount
	}

	if transaction.SendAmount == transaction.EstimateAmount && transaction.SendAmount == 1.0 {

		transaction.ReceiveAmount = transaction.EstimateAmount
	}

	return nil, transaction
}

// RequestLargeTradeInvite asks the Pro terminal to mint (or, if this cgid
// already earned one, re-return) an invite code for a completed trade. The
// $15k+ threshold and the one-per-day-per-coin-pair and one-per-payout-address caps are enforced on the
// Pro side; this call is idempotent per cgid.
func RequestLargeTradeInvite(cgid string, pair string, address string, tradeValueUSD float64) (string, error) {
	if LargeTradeAPIKey == "" {
		return "", fmt.Errorf("large trade invites not configured")
	}

	payload, err := json.Marshal(map[string]any{
		"cgid":            cgid,
		"pair":            pair,
		"address":         address,
		"trade_value_usd": tradeValueUSD,
	})
	if err != nil {
		return "", err
	}

	req, err := http.NewRequest("POST", ProURL+"/api/large-trade-invite", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+LargeTradeAPIKey)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var out struct {
		Code  string `json:"code"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		if out.Error != "" {
			return "", fmt.Errorf("%s", out.Error)
		}
		return "", fmt.Errorf("large trade invite request failed: %s", resp.Status)
	}
	return out.Code, nil
}

// CheckLargeTradeInviteEligible asks Pro (read-only) whether a trade would
// currently earn an invite. Any failure reads as "not eligible" so the UI
// never promises a code it can't deliver.
func CheckLargeTradeInviteEligible(cgid, pair, address string, tradeValueUSD float64) bool {
	if LargeTradeAPIKey == "" {
		fmt.Printf("large trade check %s: LARGE_TRADE_API_KEY is not set\n", cgid)
		return false
	}
	payload, err := json.Marshal(map[string]any{
		"cgid":            cgid,
		"pair":            pair,
		"address":         address,
		"trade_value_usd": tradeValueUSD,
	})
	if err != nil {
		return false
	}
	req, err := http.NewRequest("POST", ProURL+"/api/large-trade-invite/check", bytes.NewReader(payload))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+LargeTradeAPIKey)
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		fmt.Printf("large trade check %s: request to Pro failed: %v\n", cgid, err)
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Printf("large trade check %s: Pro returned %s (is Pro deployed with /api/large-trade-invite/check?)\n", cgid, resp.Status)
		return false
	}
	var out struct {
		Eligible bool `json:"eligible"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		fmt.Printf("large trade check %s: bad response from Pro: %v\n", cgid, err)
		return false
	}
	return out.Eligible
}

type AffiliateApplication struct {
	Email     string `json:"email"`
	Messenger string `json:"messenger"`
	Promotion string `json:"promotion"`
}

func SendAffiliateApplication(app AffiliateApplication) error {
	apiURL := fmt.Sprintf("%s/affiliate/apply", URL)
	payload, err := json.Marshal(app)
	if err != nil {
		return err
	}

	req, err := http.NewRequest("POST", apiURL, strings.NewReader(string(payload)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Add("Authorization", "Bearer "+API_KEY)

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("API error: %s", string(body))
	}
	return nil
}

type AffiliateLoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type AffiliateLoginResponse struct {
	Token string `json:"token"`
}

type AffiliateRegisterRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Token    string `json:"token"`
}

type AffiliateStats struct {
	TotalClicks     int              `json:"total_referrals"`
	TotalSwaps      int              `json:"total_completed"`
	TotalCommission float64          `json:"total_earnings"`
	PendingPayout   float64          `json:"balance"`
	AffiliateID     string           `json:"affiliate_id"`
	ReferralLink    string           `json:"referral_code"`
	Commission      float64          `json:"commission"`
	RecentSwaps     []RecentSwap     `json:"recent_swaps"`
	AllTrades       []AffiliateTrade `json:"all_trades"`
}

type AffiliateTrade struct {
	ID         string  `json:"id"`
	Date       string  `json:"date"`
	Coin1      string  `json:"coin1"`
	Coin2      string  `json:"coin2"`
	Amount     float64 `json:"amount"`
	Exchange   string  `json:"exchange"`
	Status     string  `json:"status"`
	Complete   bool    `json:"complete"`
	Commission float64 `json:"commission"`
}

type RecentSwap struct {
	Date       string  `json:"date"`
	Amount     float64 `json:"amount"`
	Coin1      string  `json:"coin1"`
	Coin2      string  `json:"coin2"`
	Commission float64 `json:"commission"`
	Exchange   string  `json:"exchange"`
}

type PayoutRequest struct {
	Amount         float64 `json:"amount"`
	PayoutCurrency string  `json:"payout_currency"` // "USDC_SOL" or "XMR"
	WalletAddress  string  `json:"wallet_address"`
}

type Payout struct {
	ID             int        `json:"id"`
	AffiliateID    int        `json:"affiliate_id"`
	Amount         float64    `json:"amount"`
	PayoutCurrency string     `json:"payout_currency"`
	WalletAddress  string     `json:"wallet_address"`
	Status         string     `json:"status"`
	AdminID        string     `json:"admin_id,omitempty"`
	AdminNotes     string     `json:"admin_notes,omitempty"`
	TxHash         string     `json:"tx_hash,omitempty"`
	RequestedAt    time.Time  `json:"requested_at"`
	ProcessedAt    *time.Time `json:"processed_at,omitempty"`
}

type PayoutHistory struct {
	PendingPayouts   []Payout `json:"pending_payouts"`
	CompletedPayouts []Payout `json:"completed_payouts"`
	TotalPaidOut     float64  `json:"total_paid_out"`
	PendingAmount    float64  `json:"pending_amount"`
}

type PayoutAction struct {
	PayoutID int    `json:"payout_id"`
	Action   string `json:"action"`
	AdminID  string `json:"admin_id"`
	TxHash   string `json:"tx_hash,omitempty"`
	Notes    string `json:"notes,omitempty"`
}

func LoginAffiliate(username, password string) (string, error) {
	apiURL := fmt.Sprintf("%s/affiliate/login", URL)

	loginReq := AffiliateLoginRequest{
		Username: username,
		Password: password,
	}

	payload, err := json.Marshal(loginReq)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequest("POST", apiURL, strings.NewReader(string(payload)))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Add("Authorization", "Bearer "+API_KEY)

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("login failed")
	}

	var loginResp AffiliateLoginResponse
	if err := json.NewDecoder(resp.Body).Decode(&loginResp); err != nil {
		return "", err
	}

	return loginResp.Token, nil
}

func RegisterAffiliate(username, email, password, token string) error {
	apiURL := fmt.Sprintf("%s/affiliate/register", URL)

	registerReq := AffiliateRegisterRequest{
		Username: username,
		Email:    email,
		Password: password,
		Token:    token,
	}

	payload, err := json.Marshal(registerReq)
	if err != nil {
		return err
	}

	req, err := http.NewRequest("POST", apiURL, strings.NewReader(string(payload)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Add("Authorization", "Bearer "+API_KEY)

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("registration failed: %s", string(body))
	}

	return nil
}

func GetAffiliateStats(token string) (*AffiliateStats, error) {
	apiURL := fmt.Sprintf("%s/affiliate/stats", URL)

	req, err := http.NewRequest("GET", apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Add("X-API-Key", API_KEY)
	req.Header.Add("Authorization", "Bearer "+API_KEY)

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("failed to get stats (status %d): %s", resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var stats AffiliateStats
	if err := json.Unmarshal(body, &stats); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w, body: %s", err, string(body))
	}

	return &stats, nil
}

func RequestPayout(token string, request PayoutRequest) (*Payout, error) {
	apiURL := fmt.Sprintf("%s/affiliate/payout/request", URL)

	payload, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest("POST", apiURL, strings.NewReader(string(payload)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Add("Authorization", "Bearer "+API_KEY)

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("payout request failed: %s", string(body))
	}

	var response struct {
		Message string `json:"message"`
		Payout  Payout `json:"payout"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&response); err != nil {
		return nil, err
	}

	return &response.Payout, nil
}

func GetPayoutHistory(token string) (*PayoutHistory, error) {
	apiURL := fmt.Sprintf("%s/affiliate/payout/history", URL)

	req, err := http.NewRequest("GET", apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Add("Authorization", "Bearer "+API_KEY)

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("failed to get payout history: %s", string(body))
	}

	var history PayoutHistory
	if err := json.NewDecoder(resp.Body).Decode(&history); err != nil {
		return nil, err
	}

	return &history, nil
}
