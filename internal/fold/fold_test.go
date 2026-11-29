package fold

import "testing"

func TestString(t *testing.T) {
	cases := map[string]string{
		"Björk":         "bjork",
		"BJÖRK":         "bjork",
		"Ágætis Byrjun": "agaetis byrjun",
		"Sigur Rós":     "sigur ros",
		"Mötley Crüe":   "motley crue",
		"Straße":        "strasse",
		"Æon":           "aeon",
		"Søren":         "soren",
		"Đorđe":         "dorde",
		"Łódź":          "lodz",
		"Beyoncé":       "beyonce",
		"Ελλάδα":        "ελλαδα",
		"plain":         "plain",
		"":              "",
	}
	for in, want := range cases {
		if got := String(in); got != want {
			t.Errorf("String(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDecomposedAndComposedAgree(t *testing.T) {
	composed, decomposed := "Björk", "Björk" // ö vs o + combining diaeresis
	if !Equal(composed, decomposed) {
		t.Errorf("composed and decomposed Björk fold differently: %q vs %q", String(composed), String(decomposed))
	}
}

func TestContains(t *testing.T) {
	if !Contains("Björk - Hyperballad", "bjork") || !Contains("Ágætis Byrjun", "AGAETIS") {
		t.Error("accent-insensitive Contains failed")
	}
	if Contains("Björk", "bjorn") {
		t.Error("matched something different")
	}
}
