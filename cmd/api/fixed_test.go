package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// serveJSON points URL at a test server that answers every request with body
// and records the last query string.
func serveJSON(t *testing.T, body string) *string {
	t.Helper()
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	old := URL
	URL = srv.URL
	t.Cleanup(func() { URL = old })
	return &query
}

const floatingQuotes = `{"rates":{"Results":[{"Exchange":"FuguSwap","Amount":1.5}]}}`

func TestFixedEstimateRequiresAPIConfirmation(t *testing.T) {
	// An API without fixed-rate support ignores ?fixed=true.
	serveJSON(t, floatingQuotes)
	if _, err := FetchEstimateFromAPI("btc", "xmr", 0.1, false, "btc", "xmr", true); !errors.Is(err, ErrFixedUnavailable) {
		t.Fatalf("err = %v, want ErrFixedUnavailable", err)
	}
}

func TestFixedEstimateConfirmed(t *testing.T) {
	q := serveJSON(t, `{"fixed":true,"rates":{"Results":[{"Exchange":"Exolix","Amount":1.4}]}}`)
	est, err := FetchEstimateFromAPI("btc", "xmr", 0.1, false, "btc", "xmr", true)
	if err != nil {
		t.Fatal(err)
	}
	if !est.Fixed {
		t.Error("Fixed = false, want true")
	}
	if want := "fixed=true"; !strings.Contains(*q, want) {
		t.Errorf("query %q lacks %q", *q, want)
	}
}

func TestFloatingEstimateNotFixed(t *testing.T) {
	q := serveJSON(t, floatingQuotes)
	est, err := FetchEstimateFromAPI("btc", "xmr", 0.1, false, "btc", "xmr", false)
	if err != nil {
		t.Fatal(err)
	}
	if est.Fixed {
		t.Error("Fixed = true for a floating request")
	}
	if want := "fixed=false"; !strings.Contains(*q, want) {
		t.Errorf("query %q lacks %q", *q, want)
	}
}

func TestFixedTradeRequiresAPIConfirmation(t *testing.T) {
	serveJSON(t, `{"transaction":{"Id":"abc","CGID":"cg1","EstimateAmount":1.4}}`)
	err, _ := CreateTradeFromAPI("btc", "xmr", 0.1, "addr", "Exolix", "btc", "xmr", "", Info{}, "test", 0, true)
	if !errors.Is(err, ErrFixedUnavailable) {
		t.Fatalf("err = %v, want ErrFixedUnavailable", err)
	}

	q := serveJSON(t, `{"transaction":{"Id":"abc","CGID":"cg1","EstimateAmount":1.4,"FixedRate":true}}`)
	err, tx := CreateTradeFromAPI("btc", "xmr", 0.1, "addr", "Exolix", "btc", "xmr", "", Info{}, "test", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if !tx.FixedRate {
		t.Error("FixedRate = false, want true")
	}
	if !strings.Contains(*q, "fixed=true") {
		t.Errorf("query %q lacks fixed=true", *q)
	}
}
