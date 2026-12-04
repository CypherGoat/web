package i18n

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var verb = regexp.MustCompile(`%[-+#0-9.]*[a-zA-Z]`)

func verbs(s string) string {
	return strings.Join(verb.FindAllString(strings.ReplaceAll(s, "%%", ""), -1), ",")
}

// Every language must define every English key, with the same printf verbs
// in the same order, so a translation can never panic or garble a page.
func TestCatalogsMatchEnglish(t *testing.T) {
	en := catalogs[EN]
	for _, l := range Languages {
		if l == EN {
			continue
		}
		c := catalogs[l]
		for k, v := range en {
			tv, ok := c[k]
			if !ok || tv == "" {
				t.Errorf("%s: missing key %q", l, k)
				continue
			}
			if a, b := verbs(v), verbs(tv); a != b {
				t.Errorf("%s: %q verbs %q != English %q", l, k, b, a)
			}
		}
		for k := range c {
			if _, ok := en[k]; !ok {
				t.Errorf("%s: key %q not in English", l, k)
			}
		}
	}
}

// Every key used from a template or Go file must exist in English.
func TestUsedKeysExist(t *testing.T) {
	use := regexp.MustCompile(`\bt[f]?\((?:ctx|c\.Request\(\)\.Context\(\)), "([^"]+)"`)
	var missing []string
	for _, dir := range []string{"../views", "../handlers"} {
		files, _ := filepath.Glob(dir + "/*.templ")
		gofiles, _ := filepath.Glob(dir + "/*.go")
		for _, f := range append(files, gofiles...) {
			if strings.HasSuffix(f, "_templ.go") || strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range use.FindAllStringSubmatch(string(b), -1) {
				if _, ok := catalogs[EN][m[1]]; !ok {
					missing = append(missing, f+": "+m[1])
				}
			}
		}
	}
	sort.Strings(missing)
	for _, m := range missing {
		t.Errorf("unknown key %s", m)
	}
}

func TestSplitAndLink(t *testing.T) {
	cases := []struct {
		path string
		lang Lang
		rest string
	}{
		{"/sv", SV, "/"}, {"/sv/about", SV, "/about"}, {"/el/swap/btc", EL, "/swap/btc"},
		{"/ru/", RU, "/"}, {"/about", EN, "/about"}, {"/svelte", EN, "/svelte"}, {"/", EN, "/"},
	}
	for _, c := range cases {
		l, rest := Split(c.path)
		if l != c.lang || rest != c.rest {
			t.Errorf("Split(%q) = %s,%q want %s,%q", c.path, l, rest, c.lang, c.rest)
		}
	}
	links := map[string]string{
		"/": "/sv", "/about": "/sv/about", "/#how-it-works": "/sv#how-it-works", "/?a=1": "/sv?a=1",
		"/static/x.css": "/static/x.css", "//evil.com": "//evil.com", "https://x.y/": "https://x.y/", "#top": "#top",
		"/icons/a.svg": "/icons/a.svg", "/generate?text=a": "/generate?text=a",
	}
	for in, want := range links {
		if got := LinkFor(SV, in); got != want {
			t.Errorf("LinkFor(sv,%q) = %q want %q", in, got, want)
		}
		if got := LinkFor(EN, in); got != in {
			t.Errorf("LinkFor(en,%q) = %q want unchanged", in, got)
		}
	}
	ctx := WithLang(context.Background(), RU, "/about?x=1")
	if got := SwitchURL(ctx, EL); got != "/el/about?x=1" {
		t.Errorf("SwitchURL = %q", got)
	}
	if got := Absolute(EN, "/"); got != "https://cyphergoat.com" {
		t.Errorf("Absolute(en,/) = %q", got)
	}
}
