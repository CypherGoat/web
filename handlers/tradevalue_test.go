package handlers

import (
	"errors"
	"testing"
	"time"

	"github.com/CypherGoat/web/cmd/api"
)

func TestTradeValueCacheFetchesOncePerTransaction(t *testing.T) {
	calls := 0
	c := newTradeValueCache(func(api.Transaction, float64) (float64, error) {
		calls++
		return 225, nil
	})
	tx := api.Transaction{CGID: "a", Coin1: "xmr", Coin2: "btc"}

	// A customer's deposit page polling for an hour.
	for i := 0; i < 240; i++ {
		v, err := c.valueUSD(tx, 5.6184)
		if err != nil || v != 225 {
			t.Fatalf("got %v, %v", v, err)
		}
	}
	if calls != 1 {
		t.Fatalf("estimate fetched %d times, want 1", calls)
	}

	// Another transaction, or another amount (the verified one), is separate.
	c.valueUSD(api.Transaction{CGID: "b"}, 5.6184)
	c.valueUSD(tx, 5.6)
	if calls != 3 {
		t.Fatalf("estimate fetched %d times, want 3", calls)
	}
}

func TestTradeValueCacheExpiry(t *testing.T) {
	now := time.Unix(0, 0)
	calls := 0
	fail := true
	c := newTradeValueCache(func(api.Transaction, float64) (float64, error) {
		calls++
		if fail {
			return 0, errors.New("coin1 not found in namings")
		}
		return 20000, nil
	})
	c.now = func() time.Time { return now }
	tx := api.Transaction{CGID: "a"}

	if _, err := c.valueUSD(tx, 1); err == nil {
		t.Fatal("want error")
	}
	now = now.Add(tradeValueErrorTTL - time.Second)
	if _, err := c.valueUSD(tx, 1); err == nil || calls != 1 {
		t.Fatalf("error not cached: calls=%d err=%v", calls, err)
	}

	// Errors are retried after their short TTL.
	fail = false
	now = now.Add(2 * time.Second)
	if v, err := c.valueUSD(tx, 1); err != nil || v != 20000 || calls != 2 {
		t.Fatalf("got %v, %v, calls=%d", v, err, calls)
	}

	// Values last much longer, then refresh.
	now = now.Add(tradeValueTTL - time.Second)
	c.valueUSD(tx, 1)
	if calls != 2 {
		t.Fatalf("value refetched early: calls=%d", calls)
	}
	now = now.Add(2 * time.Second)
	c.valueUSD(tx, 1)
	if calls != 3 {
		t.Fatalf("value not refreshed: calls=%d", calls)
	}
}

func TestTradeValueCacheBounded(t *testing.T) {
	c := newTradeValueCache(func(api.Transaction, float64) (float64, error) { return 1, nil })
	for i := 0; i < tradeValueMaxItems+50; i++ {
		c.valueUSD(api.Transaction{CGID: "x"}, float64(i))
	}
	if n := len(c.items); n > tradeValueMaxItems {
		t.Fatalf("cache grew to %d", n)
	}
}
