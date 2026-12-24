package i18n

import (
	"reflect"
	"sort"
	"testing"
)

// extractFmtVerbs extracts all fmt format verbs (e.g. "%s", "%d", "%04o",
// "%-12s", "%[1]s") in order, skipping escaped "%%".
func extractFmtVerbs(s string) []string {
	var verbs []string
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			continue
		}
		if i+1 >= len(s) {
			verbs = append(verbs, "%")
			break
		}
		if s[i+1] == '%' {
			i++
			continue
		}
		j := i + 1
		// Skip flags, width, precision, and explicit argument indexes [n].
		for j < len(s) {
			c := s[j]
			if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
				verbs = append(verbs, s[i:j+1])
				i = j
				break
			}
			j++
		}
	}
	return verbs
}

func TestCatalogParity(t *testing.T) {
	if len(enCatalog) == 0 {
		t.Fatal("enCatalog must not be empty")
	}

	var enKeys []string
	for k := range enCatalog {
		enKeys = append(enKeys, k)
	}
	sort.Strings(enKeys)

	for _, k := range enKeys {
		trVal, ok := trCatalog[k]
		if !ok {
			t.Errorf("trCatalog missing key %q", k)
			continue
		}
		enVal := enCatalog[k]
		if enVal == "" {
			t.Errorf("enCatalog[%q] is empty", k)
		}
		if trVal == "" {
			t.Errorf("trCatalog[%q] is empty", k)
		}
		enVerbs := extractFmtVerbs(enVal)
		trVerbs := extractFmtVerbs(trVal)
		if !reflect.DeepEqual(enVerbs, trVerbs) {
			t.Errorf("fmt verb mismatch for key %q: en=%v tr=%v (en=%q tr=%q)", k, enVerbs, trVerbs, enVal, trVal)
		}
	}

	for k := range trCatalog {
		if _, ok := enCatalog[k]; !ok {
			t.Errorf("trCatalog has extra key %q not in enCatalog", k)
		}
	}
}

func TestIsValidAndNormalizeSetting(t *testing.T) {
	valid := []struct {
		in   string
		norm string
	}{
		{"auto", LangAuto},
		{"AUTO", LangAuto},
		{"  Auto  ", LangAuto},
		{"en", LangEN},
		{"EN", LangEN},
		{" tr ", LangTR},
		{"TR", LangTR},
	}
	for _, tc := range valid {
		if !IsValidSetting(tc.in) {
			t.Errorf("IsValidSetting(%q) = false, want true", tc.in)
		}
		if got := NormalizeSetting(tc.in); got != tc.norm {
			t.Errorf("NormalizeSetting(%q) = %q, want %q", tc.in, got, tc.norm)
		}
	}

	if got := NormalizeSetting(""); got != LangAuto {
		t.Errorf("NormalizeSetting(\"\") = %q, want %q", got, LangAuto)
	}
	if got := NormalizeSetting("   "); got != LangAuto {
		t.Errorf("NormalizeSetting(\"   \") = %q, want %q", got, LangAuto)
	}

	for _, bad := range []string{"", "fr", "de", "tr_TR", "turkish", "english"} {
		if IsValidSetting(bad) {
			t.Errorf("IsValidSetting(%q) = true, want false", bad)
		}
	}
	if got := NormalizeSetting("FR"); got != "fr" {
		t.Errorf("NormalizeSetting(\"FR\") = %q, want \"fr\"", got)
	}
}

func TestNormalizeLocale(t *testing.T) {
	cases := []struct {
		tag  string
		want string
	}{
		{"tr", LangTR},
		{"TR", LangTR},
		{"tr_TR", LangTR},
		{"tr_TR.UTF-8", LangTR},
		{"tr_TR.utf8", LangTR},
		{"tr-TR", LangTR},
		{"tr-CY", LangTR},
		{"tr@latin", LangTR},
		{" tr_TR.UTF-8 ", LangTR},
		{"en", LangEN},
		{"en_US.UTF-8", LangEN},
		{"en-GB", LangEN},
		{"de_DE.UTF-8", LangEN},
		{"fr_FR.UTF-8", LangEN},
		{"C", LangEN},
		{"POSIX", LangEN},
		{"C.UTF-8", LangEN},
		{"C.utf8", LangEN},
		{"", LangEN},
		{"   ", LangEN},
	}
	for _, tc := range cases {
		if got := NormalizeLocale(tc.tag); got != tc.want {
			t.Errorf("NormalizeLocale(%q) = %q, want %q", tc.tag, got, tc.want)
		}
	}
}

func TestDetectFromEnv(t *testing.T) {
	cases := []struct {
		name   string
		env    map[string]string
		want   string
		wantOK bool
	}{
		{
			name:   "empty env",
			env:    map[string]string{},
			want:   "",
			wantOK: false,
		},
		{
			name:   "LANG tr",
			env:    map[string]string{"LANG": "tr_TR.UTF-8"},
			want:   LangTR,
			wantOK: true,
		},
		{
			name:   "LC_MESSAGES overrides LANG",
			env:    map[string]string{"LC_MESSAGES": "tr_TR.UTF-8", "LANG": "en_US.UTF-8"},
			want:   LangTR,
			wantOK: true,
		},
		{
			name:   "LC_ALL overrides LC_MESSAGES and LANG",
			env:    map[string]string{"LC_ALL": "en_US.UTF-8", "LC_MESSAGES": "tr_TR.UTF-8", "LANG": "tr_TR.UTF-8"},
			want:   LangEN,
			wantOK: true,
		},
		{
			name:   "LANGUAGE overrides LANG when LANG is not C",
			env:    map[string]string{"LANG": "en_US.UTF-8", "LANGUAGE": "tr"},
			want:   LangTR,
			wantOK: true,
		},
		{
			name:   "LANGUAGE overrides LC_ALL when LC_ALL is not C",
			env:    map[string]string{"LC_ALL": "en_US.UTF-8", "LANGUAGE": "tr:en"},
			want:   LangTR,
			wantOK: true,
		},
		{
			name:   "LANG=C ignores LANGUAGE (GNU gettext behavior)",
			env:    map[string]string{"LANG": "C", "LANGUAGE": "tr"},
			want:   LangEN,
			wantOK: true,
		},
		{
			name:   "LC_ALL=C ignores LANG and LANGUAGE",
			env:    map[string]string{"LC_ALL": "C", "LANG": "tr_TR.UTF-8", "LANGUAGE": "tr"},
			want:   LangEN,
			wantOK: true,
		},
		{
			name:   "LANG=POSIX ignores LANGUAGE",
			env:    map[string]string{"LANG": "POSIX", "LANGUAGE": "tr"},
			want:   LangEN,
			wantOK: true,
		},
		{
			name:   "LANG=C.UTF-8 ignores LANGUAGE",
			env:    map[string]string{"LANG": "C.UTF-8", "LANGUAGE": "tr"},
			want:   LangEN,
			wantOK: true,
		},
		{
			name:   "LANGUAGE first entry used when others empty",
			env:    map[string]string{"LANGUAGE": "tr:en"},
			want:   LangTR,
			wantOK: true,
		},
		{
			name:   "LANGUAGE skips C prefix",
			env:    map[string]string{"LANGUAGE": "C:tr_TR:en"},
			want:   LangTR,
			wantOK: true,
		},
		{
			name:   "LANGUAGE non-tr resolves to en",
			env:    map[string]string{"LANGUAGE": "de:tr"},
			want:   LangEN,
			wantOK: true,
		},
		{
			name:   "LANGUAGE all ignored falls back to LANG",
			env:    map[string]string{"LANG": "tr_TR.UTF-8", "LANGUAGE": "C:POSIX"},
			want:   LangTR,
			wantOK: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := detectFromEnv(func(k string) string { return tc.env[k] })
			if ok != tc.wantOK || got != tc.want {
				t.Fatalf("detectFromEnv(%v) = (%q, %v), want (%q, %v)", tc.env, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestResolve(t *testing.T) {
	clearLocaleEnv := func(t *testing.T) {
		t.Helper()
		t.Setenv("WIFISENTINEL_LANGUAGE", "")
		t.Setenv("LC_ALL", "")
		t.Setenv("LC_MESSAGES", "")
		t.Setenv("LANG", "")
		t.Setenv("LANGUAGE", "")
	}

	t.Run("env overrides config and OS", func(t *testing.T) {
		clearLocaleEnv(t)
		t.Setenv("LANG", "en_US.UTF-8")
		t.Setenv("WIFISENTINEL_LANGUAGE", "tr")
		if got := Resolve("en"); got != LangTR {
			t.Fatalf("Resolve(en) with env=tr = %q, want tr", got)
		}
	})

	t.Run("env auto overrides explicit config and uses OS", func(t *testing.T) {
		clearLocaleEnv(t)
		t.Setenv("LANG", "tr_TR.UTF-8")
		t.Setenv("WIFISENTINEL_LANGUAGE", "auto")
		if got := Resolve("en"); got != LangTR {
			t.Fatalf("Resolve(en) with env=auto, LANG=tr_TR.UTF-8 = %q, want tr", got)
		}
	})

	t.Run("config overrides OS", func(t *testing.T) {
		clearLocaleEnv(t)
		t.Setenv("LANG", "tr_TR.UTF-8")
		if got := Resolve("en"); got != LangEN {
			t.Fatalf("Resolve(en) with LANG=tr_TR.UTF-8 = %q, want en", got)
		}
		t.Setenv("LANG", "en_US.UTF-8")
		if got := Resolve("TR"); got != LangTR {
			t.Fatalf("Resolve(TR) with LANG=en_US.UTF-8 = %q, want tr", got)
		}
	})

	t.Run("auto uses OS locale", func(t *testing.T) {
		clearLocaleEnv(t)
		t.Setenv("LANG", "tr_TR.UTF-8")
		if got := Resolve("auto"); got != LangTR {
			t.Fatalf("Resolve(auto) with LANG=tr_TR.UTF-8 = %q, want tr", got)
		}
		t.Setenv("LANG", "fr_FR.UTF-8")
		if got := Resolve("auto"); got != LangEN {
			t.Fatalf("Resolve(auto) with LANG=fr_FR.UTF-8 = %q, want en", got)
		}
	})

	t.Run("fallback to en when env and config empty and locale is C", func(t *testing.T) {
		clearLocaleEnv(t)
		t.Setenv("LANG", "C.UTF-8")
		// Set LC_ALL to en_US so OS fallback on a Turkish host doesn't interfere.
		t.Setenv("LC_ALL", "en_US.UTF-8")
		if got := Resolve(""); got != LangEN {
			t.Fatalf("Resolve(\"\") = %q, want en", got)
		}
	})
}

func TestCatalogForAndT(t *testing.T) {
	en := For("en")
	if en.Lang() != LangEN {
		t.Fatalf("en.Lang() = %q, want en", en.Lang())
	}
	if got := en.T("common.yes"); got != "yes" {
		t.Fatalf("en.T(common.yes) = %q, want yes", got)
	}

	tr := For("TR")
	if tr.Lang() != LangTR {
		t.Fatalf("tr.Lang() = %q, want tr", tr.Lang())
	}
	if got := tr.T("common.yes"); got != "evet" {
		t.Fatalf("tr.T(common.yes) = %q, want evet", got)
	}
	if got := tr.T("common.count_items", 5); got != "5 öge" {
		t.Fatalf("tr.T(common.count_items, 5) = %q, want \"5 öge\"", got)
	}

	// Unknown language falls back to EN.
	if got := For("de").Lang(); got != LangEN {
		t.Fatalf("For(de).Lang() = %q, want en", got)
	}

	// Missing key in TR falls back to EN.
	partial := &Catalog{lang: LangTR, messages: map[string]string{}}
	if got := partial.T("common.yes"); got != "yes" {
		t.Fatalf("partial.T(common.yes) = %q, want EN fallback \"yes\"", got)
	}

	// Missing key in both returns key itself.
	if got := tr.T("missing.key.example"); got != "missing.key.example" {
		t.Fatalf("tr.T(missing) = %q, want key itself", got)
	}

	// Literal % preserved when no args are passed.
	if got := en.T("100% ready"); got != "100% ready" {
		t.Fatalf("en.T(literal percent) = %q, want \"100%% ready\"", got)
	}

	// Nil catalog safety.
	var nilCat *Catalog
	if nilCat.Lang() != LangEN || nilCat.T("common.yes") != "yes" {
		t.Fatalf("nil Catalog did not fall back to EN")
	}
}
