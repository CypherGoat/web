package views

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/CypherGoat/web/cmd/api"
)

func bridgeOffers() api.Estimates {
	mk := func(name string, recv float64) api.Estimate {
		return api.Estimate{ExchangeName: name, Coin1: "btc", Coin2: "ltc", Network1: "btc", Network2: "ltc", SendAmount: 0.05, ReceiveAmount: recv}
	}
	return api.Estimates{
		Coin1: "btc", Coin2: "ltc", Network1: "btc", Network2: "ltc", Amount: 0.05, EstimateId: 7,
		Results: []api.Estimate{mk("alpha", 62), mk("beta", 61), mk("gamma", 58)},
	}
}

func bridgeQuote(recv float64) *api.BridgeQuote {
	return &api.BridgeQuote{
		Leg1:             api.BridgeLeg{Exchange: "exolix", SendAmount: 0.05, ReceiveAmount: 20},
		Leg2:             api.BridgeLeg{Exchange: "wizardswap", SendAmount: 20, ReceiveAmount: recv},
		EstimatedReceive: recv, KYCScore: 1,
	}
}

func TestBridgeIndex(t *testing.T) {
	o := bridgeOffers()
	for recv, want := range map[float64]int{63: 0, 61.5: 1, 60: 2, 50: 3, 61: 2} {
		if got := bridgeIndex(bridgeQuote(recv), o); got != want {
			t.Errorf("recv %v: index %d, want %d", recv, got, want)
		}
	}
	if bridgeIndex(nil, o) != -1 {
		t.Error("nil bridge must not be placed")
	}
}

func TestBridgeRowSitsInList(t *testing.T) {
	var buf bytes.Buffer
	if err := EstimateCard(bridgeOffers(), "swap", nil, nil, bridgeQuote(60)).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	html := buf.String()

	list := html[strings.Index(html, `class="quote-list"`):]
	beta, bridge, gamma := strings.Index(list, "beta"), strings.Index(list, "quote--bridge"), strings.Index(list, "gamma")
	if bridge < 0 {
		t.Fatal("bridge row not inside the quote list")
	}
	if !(beta < bridge && bridge < gamma) {
		t.Errorf("bridge row out of order: beta %d, bridge %d, gamma %d", beta, bridge, gamma)
	}
	if strings.Contains(html, "route-card--bridge") {
		t.Error("old pinned bridge card still rendered")
	}

	rowStart := strings.LastIndex(list[:bridge], "<form")
	row := list[rowStart:]
	row = row[:strings.Index(row, "</form>")]
	for _, want := range []string{`data-best="false"`, `data-kyc="1"`, `data-value="60.000000"`,
		`name="exchange1" value="exolix"`, `name="exchange2" value="wizardswap"`, `name="estimateid" value="7"`, "/bridge/step2"} {
		if !strings.Contains(row, want) {
			t.Errorf("bridge row missing %s", want)
		}
	}
	if strings.Contains(row, "estimate-form-estimates") {
		t.Error("bridge row must not be picked up as a direct quote form")
	}
	if !strings.Contains(row, "3.23%") { // (62-60)/62
		t.Errorf("bridge row should show its gap to the best quote")
	}
}

func TestBridgeRowBeatsDirect(t *testing.T) {
	var buf bytes.Buffer
	EstimateCard(bridgeOffers(), "swap", nil, nil, bridgeQuote(70)).Render(context.Background(), &buf)
	html := buf.String()
	list := html[strings.Index(html, `class="quote-list"`):]
	if strings.Index(list, "quote--bridge") > strings.Index(list, "alpha") {
		t.Error("a better-paying route should come first")
	}
	// The best-rate marker stays on the best direct quote.
	if strings.Count(html, `data-best="true"`) != 1 {
		t.Error("exactly one direct quote should be marked best")
	}
}
