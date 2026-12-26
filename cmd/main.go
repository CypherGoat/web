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

package main

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/CypherGoat/web/handlers"
	"github.com/CypherGoat/web/i18n"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"github.com/skip2/go-qrcode"
	"golang.org/x/time/rate"
)

func CacheMiddleware(duration time.Duration) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			maxAge := int(duration.Seconds())
			c.Response().Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d", maxAge))
			c.Response().Header().Set("Expires", time.Now().Add(duration).Format(http.TimeFormat))
			return next(c)
		}
	}
}

func AffiliateMiddleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		affiliate := c.QueryParam("ref")
		if affiliate != "" {
			c.Set("affiliate", affiliate)
			cookie := new(http.Cookie)
			cookie.Name = "affiliate"
			cookie.Value = affiliate
			cookie.Path = "/"
			cookie.HttpOnly = true
			cookie.Secure = true
			c.SetCookie(cookie)

		}
		return next(c)
	}
}

func AnonymousNetworkDetectionMiddleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		host := c.Request().Host

		if colonIndex := strings.LastIndex(host, ":"); colonIndex != -1 {
			host = host[:colonIndex]
		}

		// Check if the host is a Tor or I2P address
		isAnonymousNetwork := strings.HasSuffix(host, ".onion") || strings.HasSuffix(host, ".i2p") || strings.HasSuffix(host, ".b32.i2p")

		c.Set("isAnonymousNetwork", isAnonymousNetwork)

		return next(c)
	}
}

func AllowedHostsMiddleware(allowedHosts []string) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			host := c.Request().Host

			if colonIndex := strings.LastIndex(host, ":"); colonIndex != -1 {
				host = host[:colonIndex]
			}

			for _, allowedHost := range allowedHosts {
				if host == allowedHost {
					return next(c)
				}
			}

			return c.String(http.StatusForbidden, "Access denied: Host not allowed")
		}
	}
}

var knownBotUserAgents = []string{
	"curl", "wget", "python-requests", "python-urllib", "go-http-client",
	"scrapy", "libwww", "httpie", "axios", "java/", "okhttp", "aiohttp",
}

func newRateLimiter(r rate.Limit, burst int) echo.MiddlewareFunc {
	return newRateLimiterBy(r, burst, handlers.ClientKey)
}

func newRateLimiterBy(r rate.Limit, burst int, key func(echo.Context) string) echo.MiddlewareFunc {
	return middleware.RateLimiterWithConfig(middleware.RateLimiterConfig{
		Store: middleware.NewRateLimiterMemoryStoreWithConfig(
			middleware.RateLimiterMemoryStoreConfig{
				Rate:      r,
				Burst:     burst,
				ExpiresIn: 5 * time.Minute,
			},
		),
		IdentifierExtractor: func(c echo.Context) (string, error) {
			return key(c), nil
		},
		ErrorHandler: func(c echo.Context, err error) error {
			return c.String(http.StatusTooManyRequests, "Too many requests")
		},
		DenyHandler: func(c echo.Context, identifier string, err error) error {
			return c.String(http.StatusTooManyRequests, "Too many requests. Please slow down.")
		},
	})
}

func BotBlockerMiddleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		ua := strings.ToLower(c.Request().Header.Get("User-Agent"))
		if ua == "" {
			return c.String(http.StatusForbidden, "Forbidden")
		}
		for _, bot := range knownBotUserAgents {
			if strings.Contains(ua, bot) {
				return c.String(http.StatusForbidden, "Forbidden")
			}
		}
		return next(c)
	}
}

func main() {
	handlers.InitHunt()

	e := echo.New()

	e.IPExtractor = echo.ExtractIPFromXFFHeader()

	allowedHosts := []string{
		"cyphergoat.com",
		"www.cyphergoat.com",
		"localhost",
		"127.0.0.1",
		"cyphergmw4huw7jzhat3misfm5jj2m4nvafockqbj7i5rrlec6mobdid.onion",
		"cjorx2hmv3jxs5sshxhw73nmkiayupim6gfye3sfts2pzmjgk5rq.b32.i2p",
	}

	e.Pre(i18n.Pre)

	e.Use(middleware.Logger())
	e.Use(middleware.Recover())
	e.Use(middleware.Secure())
	e.Use(AllowedHostsMiddleware(allowedHosts))
	e.Use(allowPayEmbedding)
	e.Use(AnonymousNetworkDetectionMiddleware)
	e.Use(AffiliateMiddleware)

	e.Use(removeTrailingSlash)

	e.Static("/static", "static")
	e.Static("/icons", "static/icons")
	e.Static("/exchanges", "static/exchanges")
	e.File("/favicon.ico", "static/icons/favicon/dark/favicon.ico")

	e.GET("/", handlers.IndexHandler, handlers.IssueSession)
	// Web UI only: requires the session cookie handed out by pages with the
	// swap form. Form only submits on click, so real users stay well under
	// these. Short-term limit per client, plus an hourly-ish quota per client
	// and per session (burst 30, then ~1/min).
	e.GET("/estimate", handlers.EstimateHandler,
		BotBlockerMiddleware,
		handlers.RequireSession,
		newRateLimiter(rate.Limit(1.0/3), 10),
		newRateLimiter(rate.Limit(60.0/3600), 30),
		newRateLimiterBy(rate.Limit(60.0/3600), 30, handlers.SessionKey),
	)
	e.GET("/step2", handlers.Step2Handler)
	e.GET("/step3", handlers.Step3Handler, BotBlockerMiddleware, newRateLimiter(rate.Limit(1.0/10), 5))
	e.GET("/split/step2", handlers.SplitStep2Handler)
	e.GET("/split/step3", handlers.SplitStep3Handler, BotBlockerMiddleware, newRateLimiter(rate.Limit(1.0/10), 5))
	e.GET("/bridge/step2", handlers.BridgeStep2Handler)
	e.GET("/bridge/step3", handlers.BridgeStep3Handler, BotBlockerMiddleware, newRateLimiter(rate.Limit(1.0/10), 5))
	e.GET("/bridge/:id", handlers.BridgeTransactionHandler)
	e.GET("/generate", generateQRCodeHandler)
	e.GET("/transaction/:id", handlers.GetTransactionHandler)
	e.GET("/track", handlers.TrackHandler)
	e.GET("/download/:id", handlers.DownloadReceiptHandler)
	e.GET("/about", handlers.AboutHandler)
	e.GET("/careers", handlers.CareersHandler)
	e.GET("/careers/distribution", handlers.CareerDistributionHandler)
	e.GET("/careers/institutional", handlers.CareerInstitutionalHandler)
	e.GET("/simplex-bot", handlers.SimplexBotHandler)
	e.GET("/mcp", handlers.MCPHandler)
	e.GET("/monerokon2026", handlers.Monerokon2026Handler)
	e.POST("/monerokon2026/check", handlers.Monerokon2026CheckHandler, BotBlockerMiddleware, newRateLimiter(rate.Limit(1.0/10), 3))
	e.POST("/monerokon2026/claim", handlers.Monerokon2026ClaimHandler, BotBlockerMiddleware, newRateLimiter(rate.Limit(1.0/30), 2))
	e.GET("/transparency", handlers.TransparencyHandler)
	e.GET("/terms", handlers.TermsHandler)
	e.GET("/contact", handlers.ContactHandler)

	e.GET("/privacy", handlers.PrivacyPolicyHandler)
	e.GET("/aml-policy", handlers.AMLPolicyHandler)

	e.GET("/health", handlers.HealthHandler)
	e.GET("/affiliate/terms", handlers.AffiliateTerms)

	e.GET("/affiliate/payout", handlers.AffiliatePayoutHandler)
	e.POST("/affiliate/payout", handlers.AffiliatePayoutHandler)
	e.GET("/affiliate/payout/history", handlers.AffiliatePayoutHistoryHandler)

	e.GET("/swap/:coin", handlers.CoinExchangeScreenHandler, handlers.IssueSession)

	e.GET("/robots.txt", handlers.RobotsHandler)

	e.GET("/sitemap.xml", handlers.SitemapHandler)

	e.GET("/exchanges", handlers.ExchangesHandler)
	e.GET("/exchange/:shortcode", handlers.ExchangeDetailHandler, handlers.IssueSession)

	e.GET("/cyphergoat-shield", handlers.CGShieldTermsHandler)

	e.POST("/challenge", handlers.ChallengeHandler, newRateLimiter(rate.Limit(1.0/5), 5))

	e.GET("/blog", handlers.BlogHandler, CacheMiddleware(1*time.Hour))
	e.GET("/blog/:slug", handlers.TWIMRedirectHandler, CacheMiddleware(1*time.Hour))

	e.GET("/this-week-in-monero", handlers.TWIMHandler, CacheMiddleware(1*time.Hour))
	e.GET("/this-week-in-monero/:slug", handlers.TWIMPostHandler, CacheMiddleware(1*time.Hour))
	e.GET("/this-week-in-monero/rss.xml", handlers.TWIMRSSHandler, CacheMiddleware(1*time.Hour))

	e.Static("/blog/images", "static/blog")

	e.GET("/affiliate", handlers.AffiliateHandler)

	e.GET("/pay", handlers.CGPayHandler)
	e.GET("/pay/create", handlers.CGPayCreateHandler, BotBlockerMiddleware, newRateLimiter(rate.Limit(1.0/10), 5))

	e.GET("/affiliate/login", handlers.AffiliateLoginHandler)
	e.POST("/affiliate/login", handlers.AffiliateLoginHandler)
	e.GET("/affiliate/register", handlers.AffiliateRegisterHandler)
	e.POST("/affiliate/register", handlers.AffiliateRegisterHandler)
	e.GET("/affiliate/dashboard", handlers.AffiliateDashboardHandler)
	e.GET("/affiliate/logout", handlers.AffiliateLogoutHandler)

	e.GET("/affiliate/terms", handlers.AffiliateTerms)

	e.GET("/guides", handlers.GuidesIndexHandler)
	e.GET("/guides/rss.xml", handlers.GuidesRSSHandler)
	e.GET("/guides/:slug", handlers.GuidesPostHandler)

	e.GET("/saferoute", handlers.SafeRouteHandler)

	// Permanently withdrawn pages: 410 so search engines deindex them.
	e.GET("/binance-eu", handlers.GoneHandler)

	e.HTTPErrorHandler = func(err error, c echo.Context) {
		code := http.StatusInternalServerError
		if he, ok := err.(*echo.HTTPError); ok {
			code = he.Code
		}
		switch code {
		case http.StatusNotFound:
			handlers.NotFoundHandler(c)
		case http.StatusGone:
			handlers.GoneHandler(c)
		default:
			c.String(code, err.Error())
		}
	}
	e.Logger.Fatal(e.Start(":4200"))
}

func generateQRCodeHandler(c echo.Context) error {
	text := c.QueryParam("text")
	if text == "" {
		return c.String(http.StatusBadRequest, "Text query parameter is required")
	}
	png, err := qrcode.Encode(text, qrcode.Medium, 256)
	if err != nil {
		return c.String(http.StatusInternalServerError, "Failed to generate QR code")
	}
	return c.Blob(http.StatusOK, "image/png", png)
}

func removeTrailingSlash(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		path := c.Request().URL.Path

		if path == "/" {
			return next(c)
		}

		if strings.HasSuffix(path, "/") {
			// Collapse leading slashes/backslashes to one: "//evil.com/" would
			// otherwise redirect to "//evil.com", which browsers treat as
			// a protocol-relative URL to another host.
			targetPath := i18n.L(c.Request().Context(), "/"+strings.TrimLeft(strings.TrimSuffix(path, "/"), "/\\"))
			query := c.Request().URL.RawQuery
			if query != "" {
				targetPath = targetPath + "?" + query
			}
			return c.Redirect(http.StatusMovedPermanently, targetPath)
		}

		return next(c)
	}
}

func allowPayEmbedding(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		path := c.Request().URL.Path
		if path == "/pay" || strings.HasPrefix(path, "/pay/") {
			c.Response().Header().Set("X-Frame-Options", "ALLOWALL")
		}
		return next(c)
	}
}
