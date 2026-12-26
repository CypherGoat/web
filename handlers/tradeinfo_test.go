package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
)

func TestTradeInfoOnlyForRequireIPExchanges(t *testing.T) {
	e := echo.New()
	newCtx := func(host string) echo.Context {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Host = host
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; rv:128.0) Gecko/20100101 Firefox/128.0")
		req.Header.Set("Accept-Language", "en-US")
		c := e.NewContext(req, httptest.NewRecorder())
		c.Set("isAnonymousNetwork", true)
		return c
	}

	// Exchange that does not require IP, reached over Tor: nothing.
	info := tradeInfo(newCtx("example.onion"), "majesticbank")
	if info.UserAgent != "" || info.IP != "" || info.LangList != "" {
		t.Fatalf("info sent for exchange without RequireIP: %+v", info)
	}

	// Exchange that requires IP, reached over Tor: everything, UA included.
	info = tradeInfo(newCtx("example.onion"), "unknown", "alfacash")
	if info.UserAgent == "" || info.IP == "" || info.LangList == "" {
		t.Fatalf("missing info for RequireIP exchange: %+v", info)
	}
}
