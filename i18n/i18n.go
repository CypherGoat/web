// Package i18n provides request-scoped localisation.
//
// The language is chosen by a URL path prefix (/sv, /el, /ru). English has no
// prefix. Middleware strips the prefix before routing, so every route is
// registered once, and stores the language in the request context. Templates
// call T(ctx, key) for text and L(ctx, path) for internal links.
//
// Catalogs are flat JSON files in locales/. A missing key falls back to
// English, then to the key itself, so untranslated strings never break a page.
package i18n

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"net/url"
	"strings"

	"github.com/labstack/echo/v4"
)

// Enabled turns on the /sv, /el and /ru routes, the language switcher and
// hreflang tags. Off by default; set CG_I18N=1 to enable.
var Enabled = os.Getenv("CG_I18N") == "1"

type Lang string

const (
	EN Lang = "en"
	SV Lang = "sv"
	EL Lang = "el"
	RU Lang = "ru"
)

// Languages lists supported languages in switcher order.
var Languages = []Lang{EN, SV, EL, RU}

// NativeName is the language's own name, shown in the switcher.
func (l Lang) NativeName() string {
	switch l {
	case SV:
		return "Svenska"
	case EL:
		return "Ελληνικά"
	case RU:
		return "Русский"
	}
	return "English"
}

// Prefix is the URL path prefix ("" for English).
func (l Lang) Prefix() string {
	if l == EN || l == "" {
		return ""
	}
	return "/" + string(l)
}

// OGLocale is the Open Graph locale tag.
func (l Lang) OGLocale() string {
	switch l {
	case SV:
		return "sv_SE"
	case EL:
		return "el_GR"
	case RU:
		return "ru_RU"
	}
	return "en_US"
}

//go:embed locales/*.json
var localeFS embed.FS

var catalogs = map[Lang]map[string]string{}

func init() {
	for _, l := range Languages {
		b, err := localeFS.ReadFile("locales/" + string(l) + ".json")
		if err != nil {
			panic(fmt.Sprintf("i18n: missing catalog %s: %v", l, err))
		}
		m := map[string]string{}
		if err := json.Unmarshal(b, &m); err != nil {
			panic(fmt.Sprintf("i18n: bad catalog %s: %v", l, err))
		}
		catalogs[l] = m
	}
}

// Catalog returns the raw catalog for a language (read-only).
func Catalog(l Lang) map[string]string { return catalogs[l] }

type ctxKey int

const (
	langKey ctxKey = iota
	pathKey
)

// WithLang returns ctx carrying the language and the unprefixed request URI
// (path plus query), which the language switcher uses.
func WithLang(ctx context.Context, l Lang, uri string) context.Context {
	ctx = context.WithValue(ctx, langKey, l)
	return context.WithValue(ctx, pathKey, uri)
}

// FromContext returns the request language, defaulting to English.
func FromContext(ctx context.Context) Lang {
	if l, ok := ctx.Value(langKey).(Lang); ok {
		return l
	}
	return EN
}

// CurrentURI is the unprefixed path+query of the current request.
func CurrentURI(ctx context.Context) string {
	if s, ok := ctx.Value(pathKey).(string); ok && s != "" {
		return s
	}
	return "/"
}

// lookup finds key in l's catalog, then English.
func lookup(l Lang, key string) string {
	if s, ok := catalogs[l][key]; ok && s != "" {
		return s
	}
	if s, ok := catalogs[EN][key]; ok {
		return s
	}
	return key
}

// T translates key.
func T(ctx context.Context, key string) string {
	return lookup(FromContext(ctx), key)
}

// Tf translates key and applies fmt.Sprintf with args.
func Tf(ctx context.Context, key string, args ...any) string {
	return fmt.Sprintf(lookup(FromContext(ctx), key), args...)
}

// L prefixes an internal path with the request language. Absolute URLs,
// protocol-relative URLs, fragments-only and static asset paths are returned
// unchanged.
func L(ctx context.Context, path string) string {
	return LinkFor(FromContext(ctx), path)
}

// LinkFor is L for an explicit language.
func LinkFor(l Lang, path string) string {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || isAssetPath(path) {
		return path
	}
	p := l.Prefix()
	if p == "" {
		return path
	}
	if path == "/" {
		return p
	}
	if strings.HasPrefix(path, "/?") || strings.HasPrefix(path, "/#") {
		return p + path[1:]
	}
	return p + path
}

func isAssetPath(p string) bool {
	for _, a := range []string{"/static/", "/icons/", "/favicon.ico", "/generate", "/blog/images/", "/health"} {
		if strings.HasPrefix(p, a) {
			return true
		}
	}
	return false
}

// SwitchURL is the current page in language l.
func SwitchURL(ctx context.Context, l Lang) string {
	return LinkFor(l, CurrentURI(ctx))
}

// Absolute returns the canonical absolute URL for path in language l.
func Absolute(l Lang, path string) string {
	u := "https://cyphergoat.com" + LinkFor(l, path)
	if u == "https://cyphergoat.com/" {
		return "https://cyphergoat.com"
	}
	return u
}

// Redirect is echo's Redirect with the language prefix kept on internal paths.
func Redirect(c echo.Context, code int, target string) error {
	return c.Redirect(code, L(c.Request().Context(), target))
}

// Split removes a leading language prefix from path.
func Split(path string) (Lang, string) {
	for _, l := range Languages {
		p := l.Prefix()
		if p == "" {
			continue
		}
		if path == p {
			return l, "/"
		}
		if strings.HasPrefix(path, p+"/") {
			return l, path[len(p):]
		}
	}
	return EN, path
}

// Pre is a pre-routing middleware (use with e.Pre) that strips the language
// prefix from the request path and stores the language in the context.
// A request to "/en/..." redirects to the unprefixed URL.
func Pre(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if !Enabled {
			return next(c)
		}
		r := c.Request()
		if r.URL.Path == "/en" || strings.HasPrefix(r.URL.Path, "/en/") {
			target := strings.TrimPrefix(r.URL.Path, "/en")
			if target == "" {
				target = "/"
			}
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			return c.Redirect(http.StatusMovedPermanently, target)
		}
		lang, rest := Split(r.URL.Path)
		uri := rest
		if r.URL.RawQuery != "" {
			uri += "?" + r.URL.RawQuery
		}
		if lang != EN {
			r.URL.Path = rest
			r.URL.RawPath = ""
			r.RequestURI = uri
		}
		c.SetRequest(r.WithContext(WithLang(r.Context(), lang, uri)))
		return next(c)
	}
}

// JSONMap returns the catalog entries whose key starts with prefix as a map
// (prefix stripped), for the client-side script. English fills gaps.
func JSONMap(ctx context.Context, prefix string) map[string]string {
	out := map[string]string{}
	for k := range catalogs[EN] {
		if strings.HasPrefix(k, prefix) {
			out[strings.TrimPrefix(k, prefix)] = lookup(FromContext(ctx), k)
		}
	}
	return out
}

// QueryEscape is re-exported so templates need not import net/url.
func QueryEscape(s string) string { return url.QueryEscape(s) }
