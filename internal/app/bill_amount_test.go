package app

import "testing"

func TestRoundPartsCents(t *testing.T) {
	tests := []struct {
		price      int64
		partsMicro int64
		want       int64
	}{
		{price: 1000, partsMicro: 12000000, want: 12000},
		{price: 100, partsMicro: 500000, want: 50},
		{price: 1, partsMicro: 500000, want: 1},
		{price: 1, partsMicro: 499999, want: 0},
	}

	for _, test := range tests {
		if got := roundPartsCents(test.price, test.partsMicro); got != test.want {
			t.Fatalf(
				"roundPartsCents(%d, %d) = %d, want %d",
				test.price,
				test.partsMicro,
				got,
				test.want,
			)
		}
	}
}

func TestParseAmountAllowsZero(t *testing.T) {
	amount, err := parseAmountCents("0")
	if err != nil {
		t.Fatal(err)
	}
	if amount != 0 {
		t.Fatalf("amount = %d, want 0", amount)
	}
}
