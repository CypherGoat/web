package handlers

import (
	"fmt"
	"sync"
	"time"

	"github.com/CypherGoat/web/cmd/api"
)

// The transaction page values each trade in USD to decide on large-trade
// Pro invites. The only source for that value is the API's /estimate, which
// quotes every exchange and saves an estimate row under web's API key. The
// deposit page refetches itself every 15 s while a swap is pending, so
// without this cache one waiting customer caused ~240 estimate calls (and
// rows) an hour, for a value that can't change: it's derived from the
// swap's fixed amounts.
//
// Values are cached per transaction and amount. Failed lookups are cached
// briefly so a pair the estimate API can't price isn't retried every poll.

const (
	tradeValueTTL      = 6 * time.Hour
	tradeValueErrorTTL = 10 * time.Minute
	tradeValueMaxItems = 10000
)

type tradeValueKey struct {
	cgid   string
	amount float64
}

type tradeValueEntry struct {
	usd     float64
	err     error
	expires time.Time
}

type tradeValueCache struct {
	mu    sync.Mutex
	items map[tradeValueKey]tradeValueEntry
	fetch func(api.Transaction, float64) (float64, error)
	now   func() time.Time
}

func newTradeValueCache(fetch func(api.Transaction, float64) (float64, error)) *tradeValueCache {
	return &tradeValueCache{
		items: make(map[tradeValueKey]tradeValueEntry),
		fetch: fetch,
		now:   time.Now,
	}
}

func fetchTradeValueUSD(tx api.Transaction, amount float64) (float64, error) {
	estimates, err := api.FetchEstimateFromAPI(tx.Coin1, tx.Coin2, amount, false, tx.Network1, tx.Network2, false)
	if err != nil {
		fmt.Printf("large trade %s: valuing trade failed: %v\n", tx.CGID, err)
		return 0, err
	}
	return estimates.TradeValue_fiat, nil
}

var tradeValues = newTradeValueCache(fetchTradeValueUSD)

// valueUSD returns the USD value of amount of the transaction's send coin.
// Concurrent first lookups for the same key may both fetch; that's harmless
// and keeps the lock out of the network call.
func (c *tradeValueCache) valueUSD(tx api.Transaction, amount float64) (float64, error) {
	key := tradeValueKey{cgid: tx.CGID, amount: amount}
	now := c.now()

	c.mu.Lock()
	if e, ok := c.items[key]; ok && now.Before(e.expires) {
		c.mu.Unlock()
		return e.usd, e.err
	}
	c.mu.Unlock()

	usd, err := c.fetch(tx, amount)

	ttl := tradeValueTTL
	if err != nil {
		ttl = tradeValueErrorTTL
	}
	c.mu.Lock()
	if len(c.items) >= tradeValueMaxItems {
		for k, e := range c.items {
			if !now.Before(e.expires) {
				delete(c.items, k)
			}
		}
		if len(c.items) >= tradeValueMaxItems {
			c.items = make(map[tradeValueKey]tradeValueEntry)
		}
	}
	c.items[key] = tradeValueEntry{usd: usd, err: err, expires: now.Add(ttl)}
	c.mu.Unlock()
	return usd, err
}
