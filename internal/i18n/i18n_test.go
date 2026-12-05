package i18n

import "testing"

func TestFrenchAndEnglishTranslations(t *testing.T) {
	if got := T("fr", "ui.bills"); got != "Dépenses" {
		t.Fatalf("French bills = %q, want Dépenses", got)
	}
	if got := T("en", "ui.bills"); got != "Bills" {
		t.Fatalf("English bills = %q, want Bills", got)
	}
}

func TestNormalize(t *testing.T) {
	if got := Normalize("fr-CA"); got != "fr" {
		t.Fatalf("Normalize(fr-CA) = %q, want fr", got)
	}
	if got := Normalize("de"); got != "en" {
		t.Fatalf("Normalize(de) = %q, want en", got)
	}
}

func TestFrenchLocaleContainsEnglishKeys(t *testing.T) {
	for key := range translations["en"] {
		if _, ok := translations["fr"][key]; !ok {
			t.Errorf("French locale is missing key %q", key)
		}
	}
}
