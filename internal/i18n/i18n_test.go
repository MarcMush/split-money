package i18n

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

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

func TestFromRequestUsesURLLanguagePrefix(t *testing.T) {
	request := httptest.NewRequest("GET", "/fr/t/example/families", nil)
	request.AddCookie(&http.Cookie{Name: cookieName, Value: "en"})
	if got := FromRequest(request); got != "fr" {
		t.Fatalf("FromRequest(/fr/t/example/families) = %q, want fr", got)
	}
}

func TestSupportedLanguages(t *testing.T) {
	if !Supported("en") || !Supported("fr") {
		t.Fatal("English and French locales should be supported")
	}
	if Supported("de") {
		t.Fatal("German should not be supported")
	}
}

func TestFromRequestFindsSupportedAcceptLanguage(t *testing.T) {
	request := httptest.NewRequest("GET", "/", nil)
	request.Header.Set("Accept-Language", "de-DE, fr-CA;q=0.9, en;q=0.8")
	if got := FromRequest(request); got != "fr" {
		t.Fatalf("FromRequest with unsupported first language = %q, want fr", got)
	}
}
