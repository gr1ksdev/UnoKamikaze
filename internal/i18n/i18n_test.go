package i18n

import (
	"strings"
	"testing"
)

// A new key without all four translations must break here, not reach a
// player as an empty or wrong-language text.
func TestCatalogComplete(t *testing.T) {
	for _, lang := range All {
		catalog := catalogs[lang]
		if len(catalog) != len(Keys) {
			t.Fatalf("%s catalog has %d texts, want %d keys", lang, len(catalog), len(Keys))
		}
		for _, key := range Keys {
			if strings.TrimSpace(catalog[key]) == "" {
				t.Errorf("%s missing %s", lang, key)
			}
		}
		for key := range catalog {
			found := false
			for _, known := range Keys {
				if known == key {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("%s has unknown key %s", lang, key)
			}
		}
	}
}

// Placeholders must survive translation: a dropped %s breaks formatting.
func TestCatalogPlaceholdersMatch(t *testing.T) {
	for _, key := range Keys {
		for _, verb := range []string{"%s", "%d"} {
			want := strings.Count(catalogs[PT][key], verb)
			for _, lang := range All {
				if got := strings.Count(catalogs[lang][key], verb); got != want {
					t.Errorf("%s %s has %d %s placeholders, want %d", lang, key, got, verb, want)
				}
			}
		}
	}
}

func TestDetect(t *testing.T) {
	for code, want := range map[string]Lang{
		"pt-br": PT, "pt": PT, "en": EN, "en-US": EN,
		"es": ES, "es-419": ES, "ru": RU, "RU": RU,
		"": EN, "de": EN, "fr-FR": EN, "  ": EN,
	} {
		if got := Detect(code); got != want {
			t.Errorf("Detect(%q) = %s, want %s", code, got, want)
		}
	}
}

func TestTFallback(t *testing.T) {
	if got := T(Lang("de"), WelcomeTitle); got != catalogEN[WelcomeTitle] {
		t.Errorf("unsupported language should fall back to English, got %q", got)
	}
	if got := T(PT, Key("nope")); got == "" {
		t.Error("unknown key must never render empty")
	}
	if got := T(EN, GroupOnlyWarning, "/help"); !strings.Contains(got, "/help") {
		t.Errorf("placeholder not filled: %q", got)
	}
}

// Gabriel asked to drop "Kamikaze" from every user-facing text
// (2026-12-29): the bot is just Uno now. Repository/module names are
// internal and stay; no catalog text may carry the old name.
func TestCatalogHasNoKamikaze(t *testing.T) {
	for _, lang := range All {
		for key, text := range catalogs[lang] {
			if strings.Contains(strings.ToLower(text), "kamikaze") {
				t.Errorf("%s %s still says Kamikaze: %q", lang, key, text)
			}
		}
	}
	if got := T(PT, WelcomeTitle); got != "👋 Bem-vindo ao Uno!" {
		t.Errorf("pt welcome = %q", got)
	}
}

func TestCardWordPlurals(t *testing.T) {
	for _, tc := range []struct {
		lang Lang
		n    int
		want string
	}{
		{PT, 1, "carta"}, {PT, 2, "cartas"},
		{EN, 1, "card"}, {EN, 4, "cards"},
		{ES, 1, "carta"}, {ES, 4, "cartas"},
		{RU, 1, "карта"}, {RU, 2, "карты"}, {RU, 4, "карты"},
		{RU, 5, "карт"}, {RU, 11, "карт"}, {RU, 21, "карта"}, {RU, 22, "карты"},
	} {
		if got := CardWord(tc.lang, tc.n); got != tc.want {
			t.Errorf("CardWord(%s, %d) = %q, want %q", tc.lang, tc.n, got, tc.want)
		}
	}
}
