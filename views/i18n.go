package views

import (
	"context"

	"github.com/CypherGoat/web/i18n"
)

// Short aliases used from .templ files.

// t translates key for the request language.
func t(ctx context.Context, key string) string { return i18n.T(ctx, key) }

// tf translates key and formats it with args.
func tf(ctx context.Context, key string, args ...any) string { return i18n.Tf(ctx, key, args...) }

// l prefixes an internal path with the request language.
func l(ctx context.Context, path string) string { return i18n.L(ctx, path) }

// langCode is the value for <html lang>.
func langCode(ctx context.Context) string { return string(i18n.FromContext(ctx)) }

// clientStrings are the "js.*" catalog entries handed to static/js via a
// JSON <script> element.
func clientStrings(ctx context.Context) map[string]string {
	return i18n.JSONMap(ctx, "js.")
}

// altLangs are the languages offered in the switcher.
func altLangs() []i18n.Lang {
	if !i18n.Enabled {
		return nil
	}
	return i18n.Languages
}

func switchURL(ctx context.Context, lang i18n.Lang) string { return i18n.SwitchURL(ctx, lang) }

func ogLocale(ctx context.Context) string { return i18n.FromContext(ctx).OGLocale() }

// absURL is the absolute canonical URL for path in the request language.
func absURL(ctx context.Context, path string) string {
	return i18n.Absolute(i18n.FromContext(ctx), path)
}

// hreflangs returns an alternate link for each language plus x-default.
func hreflangURL(lang i18n.Lang, path string) string { return i18n.Absolute(lang, path) }

func coinToLabel(ctx context.Context, side string) string {
	if side == "send" {
		return t(ctx, "swap.coin_send")
	}
	return t(ctx, "swap.coin_receive")
}

func currentAttr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
