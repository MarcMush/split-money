package app

import "testing"

func TestFormatCurrency(t *testing.T) {
	tests := []struct {
		name     string
		language string
		currency string
		cents    int64
		want     string
	}{
		{name: "French euro", language: "fr", currency: "EUR", cents: 1234, want: "12,34 €"},
		{name: "English euro", language: "en", currency: "EUR", cents: 1234, want: "€12.34"},
		{name: "English dollar", language: "en", currency: "USD", cents: 1234, want: "$12.34"},
		{name: "French negative euro", language: "fr", currency: "EUR", cents: -1234, want: "-12,34 €"},
		{name: "Unknown code", language: "fr", currency: "XYZ", cents: 1234, want: "12,34 XYZ"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := formatCurrency(test.language, test.currency, test.cents)
			if got != test.want {
				t.Fatalf("formatCurrency(%q, %q, %d) = %q, want %q", test.language, test.currency, test.cents, got, test.want)
			}
		})
	}
}
