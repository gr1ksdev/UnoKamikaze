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
		want := strings.Count(catalogs[PT][key], "%s")
		for _, lang := range All {
			if got := strings.Count(catalogs[lang][key], "%s"); got != want {
				t.Errorf("%s %s has %d placeholders, want %d", lang, key, got, want)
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
