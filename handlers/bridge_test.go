package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/CypherGoat/web/cmd/api"
	"github.com/labstack/echo/v4"
)

// fakeAPI stands in for the CypherGoat API and records every request.
type fakeAPI struct {
	mu   sync.Mutex
	reqs []*http.Request
	body map[string]string // path -> JSON response
}

func newFakeAPI(t *testing.T, body map[string]string) *fakeAPI {
	f := &fakeAPI{body: body}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.reqs = append(f.reqs, r)
		f.mu.Unlock()
		b, ok := f.body[r.URL.Path+"?id="+r.URL.Query().Get("id")]
		if !ok {
			b, ok = f.body[r.URL.Path]
		}
		if !ok {
			b = `{"error":"not found"}`
		}
		w.Write([]byte(b))
	}))
	old := api.URL
	api.URL = srv.URL
	t.Cleanup(func() { srv.Close(); api.URL = old })
	return f
}

func (f *fakeAPI) last(path string) *http.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.reqs) - 1; i >= 0; i-- {
		if f.reqs[i].URL.Path == path {
			return f.reqs[i]
		}
	}
	return nil
}

func bridgeQuery(over map[string]string) string {
	v := url.Values{
		"coin1": {"btc"}, "coin2": {"ltc"}, "network1": {"btc"}, "network2": {"ltc"},
		"amount": {"0.05"}, "xmramount": {"20"}, "finalamount": {"60"},
		"exchange1": {"exolix"}, "exchange2": {"wizardswap"},
		"address": {"ltc1qexampleaddress"},
	}
	for k, val := range over {
		if val == "" {
			v.Del(k)
		} else {
			v.Set(k, val)
		}
	}
	return v.Encode()
}

func run(h echo.HandlerFunc, target string) *httptest.ResponseRecorder {
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	rec := httptest.NewRecorder()
	if err := h(e.NewContext(req, rec)); err != nil {
		e.HTTPErrorHandler(err, e.NewContext(req, rec))
	}
	return rec
}

func TestBridgeStep2RejectsBadQuotes(t *testing.T) {
	cases := map[string]map[string]string{
		"same exchange":      {"exchange2": "exolix"},
		"same exchange case": {"exchange2": "EXOLIX"},
		"xmr coin1":          {"coin1": "xmr", "network1": "xmr"},
		"xmr coin2":          {"coin2": "XMR", "network2": "xmr"},
		"missing exchange":   {"exchange1": ""},
		"nan amount":         {"amount": "NaN"},
		"inf amount":         {"amount": "Inf"},
		"negative amount":    {"amount": "-1"},
		"missing network":    {"network2": ""},
	}
	for name, over := range cases {
		rec := run(BridgeStep2Handler, "/bridge/step2?"+bridgeQuery(over))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400", name, rec.Code)
		}
	}
	if rec := run(BridgeStep2Handler, "/bridge/step2?"+bridgeQuery(nil)); rec.Code != http.StatusOK {
		t.Fatalf("valid quote: got %d", rec.Code)
	}
}

func TestBridgeStep3PinsQuotedExchanges(t *testing.T) {
	f := newFakeAPI(t, map[string]string{
		"/swap/bridge": `{"transaction1":{"CGID":"cg-1","Address":"bc1qdeposit","Provider":"exolix","Id":"x1"},
		                  "transaction2":{"CGID":"cg-2","Address":"8xmrdeposit","Provider":"wizardswap","Id":"x2"},
		                  "bridge_group_id":"g1"}`,
	})
	rec := run(BridgeStep3Handler, "/bridge/step3?"+bridgeQuery(nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/bridge/cg-1" {
		t.Fatalf("want 303 to /bridge/cg-1, got %d %q", rec.Code, rec.Header().Get("Location"))
	}
	r := f.last("/swap/bridge")
	if r == nil {
		t.Fatal("API not called")
	}
	q := r.URL.Query()
	for k, want := range map[string]string{
		"partner1": "exolix", "partner2": "wizardswap", "amount": "0.05",
		"address": "ltc1qexampleaddress", "coin1": "btc", "coin2": "ltc", "source": "clearnet-main",
	} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, q.Get(k), want)
		}
	}
}

const (
	leg1JSON = `{"transaction":{"CGID":"cg-1","Address":"bc1qdeposit","Provider":"exolix","Id":"x1","Status":"%s",
		"Coin1":"btc","Coin2":"xmr","Network1":"btc","Network2":"xmr","SendAmount":0.05,"EstimateAmount":20,
		"DestinationAddress":"8xmrdeposit","BridgeLeg":1,"BridgePeer":"cg-2"}}`
	leg2JSON = `{"transaction":{"CGID":"cg-2","Address":"8xmrdeposit","Provider":"wizardswap","Id":"x2","Status":"%s",
		"Coin1":"xmr","Coin2":"ltc","Network1":"xmr","Network2":"ltc","SendAmount":20,"EstimateAmount":60,
		"DestinationAddress":"ltc1quser","BridgeLeg":2,"BridgePeer":"cg-1"}}`
)

func bridgeFake(t *testing.T, leg1Status, leg2Status string) *fakeAPI {
	return newFakeAPI(t, map[string]string{
		"/transaction?id=cg-1":     fmt.Sprintf(leg1JSON, leg1Status),
		"/transaction?id=cg-2":     fmt.Sprintf(leg2JSON, leg2Status),
		"/transaction?id=cg-plain": `{"transaction":{"CGID":"cg-plain","Address":"bc1q","Provider":"exolix","Coin1":"btc","Coin2":"ltc"}}`,
	})
}

func TestBridgePageShowsOnlyLeg1Deposit(t *testing.T) {
	bridgeFake(t, "", "")
	rec := runParam(BridgeTransactionHandler, "/bridge/cg-1", "cg-1")
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "bc1qdeposit") {
		t.Error("leg 1 deposit address missing")
	}
	if strings.Contains(body, "8xmrdeposit") {
		t.Error("page shows leg 2's XMR deposit address: the user must never send there")
	}
	if !strings.Contains(body, "Waiting for leg 1&#39;s XMR") && !strings.Contains(body, "Waiting for leg 1's XMR") {
		t.Error("leg 2 not described as waiting on leg 1")
	}
	if !strings.Contains(body, "60") {
		t.Error("estimated receive amount missing")
	}
}

func TestBridgePageAfterDeposit(t *testing.T) {
	bridgeFake(t, "exchanging", "")
	body := runParam(BridgeTransactionHandler, "/bridge/cg-1", "cg-1").Body.String()
	if strings.Contains(body, "bc1qdeposit") || strings.Contains(body, "8xmrdeposit") {
		t.Error("no deposit address may show once leg 1 is funded")
	}
	if !strings.Contains(body, "Private swap in progress") {
		t.Error("headline should say in progress")
	}
}

func TestBridgePageRedirects(t *testing.T) {
	bridgeFake(t, "", "")
	for _, c := range []struct{ id, want string }{
		{"cg-2", "/bridge/cg-1"},              // leg 2 -> leg 1's page
		{"cg-plain", "/transaction/cg-plain"}, // not a bridge
	} {
		rec := runParam(BridgeTransactionHandler, "/bridge/"+c.id, c.id)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != c.want {
			t.Errorf("%s: got %d %q, want %q", c.id, rec.Code, rec.Header().Get("Location"), c.want)
		}
	}
	if rec := runParam(BridgeTransactionHandler, "/bridge/nope", "nope"); rec.Code != http.StatusNotFound {
		t.Errorf("unknown id: got %d", rec.Code)
	}
}

func TestTransactionPageRedirectsBridgeLegs(t *testing.T) {
	bridgeFake(t, "", "")
	for _, id := range []string{"cg-1", "cg-2"} {
		rec := runParam(GetTransactionHandler, "/transaction/"+id, id)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/bridge/"+id {
			t.Errorf("%s: got %d %q", id, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func runParam(h echo.HandlerFunc, target, id string) *httptest.ResponseRecorder {
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	c.SetParamNames("id")
	c.SetParamValues(id)
	if err := h(c); err != nil {
		e.HTTPErrorHandler(err, c)
	}
	return rec
}

func TestBridgeStep3ErrorShowsForm(t *testing.T) {
	for name, resp := range map[string]string{
		"api error":       `{"error":"failed to create leg 1"}`,
		"no leg1 address": `{"transaction1":{"CGID":"cg-1"},"transaction2":{"CGID":"cg-2","Address":"8x"}}`,
	} {
		newFakeAPI(t, map[string]string{"/swap/bridge": resp})
		rec := run(BridgeStep3Handler, "/bridge/step3?"+bridgeQuery(nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "couldn't be created") {
			t.Errorf("%s: want address form with error, got %d", name, rec.Code)
		}
	}
	f := newFakeAPI(t, nil)
	rec := run(BridgeStep3Handler, "/bridge/step3?"+bridgeQuery(map[string]string{"address": ""}))
	if f.last("/swap/bridge") != nil {
		t.Error("trade created without an address")
	}
	if !strings.Contains(rec.Body.String(), "couldn't be created") {
		t.Error("missing address: no error shown")
	}
}

func TestDecorateBridgeQuote(t *testing.T) {
	q := func(a, b string) *api.BridgeQuote {
		return &api.BridgeQuote{Leg1: api.BridgeLeg{Exchange: a}, Leg2: api.BridgeLeg{Exchange: b}}
	}
	got := decorateBridgeQuote(q("exolix", "wizardswap"), false)
	want := exchangeKYCScore("exolix")
	if k := exchangeKYCScore("wizardswap"); k > want {
		want = k
	}
	if got == nil || got.KYCScore != want {
		t.Fatalf("KYC: got %+v, want %d", got, want)
	}
	if got := decorateBridgeQuote(q("exolix", "no-such-exchange"), false); got.KYCScore != unknownExchangeKYC {
		t.Errorf("unknown leg exchange: KYC %d, want %d", got.KYCScore, unknownExchangeKYC)
	}
	if decorateBridgeQuote(q("exolix", "changenow"), true) != nil {
		t.Error("route through an exchange blocked on Tor must be dropped for Tor visitors")
	}
	if decorateBridgeQuote(q("exolix", "changenow"), false) == nil {
		t.Error("clearnet visitor should keep the route")
	}
	if decorateBridgeQuote(nil, false) != nil {
		t.Error("nil in, nil out")
	}
}
