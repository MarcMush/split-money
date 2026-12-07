package app

import (
	"testing"

	"github.com/MarcMush/split-money/internal/store"
)

func TestTransferSettlesSuggestedBalance(t *testing.T) {
	database, err := store.Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	trip, err := database.CreateTrip("Settlement", "", "", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	family, err := database.CreateFamily(trip.ID, "Family", "separate", 0)
	if err != nil {
		t.Fatal(err)
	}
	alice, err := database.CreatePerson(trip.ID, family.ID, "Alice")
	if err != nil {
		t.Fatal(err)
	}
	bob, err := database.CreatePerson(trip.ID, family.ID, "Bob")
	if err != nil {
		t.Fatal(err)
	}
	event, err := database.CreateEvent(trip.ID, "Dinner", "2026-07-10", "meal")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetFamilyEventAttendance(
		trip.ID, family.ID, event.ID, 0, []int64{alice.ID, bob.ID},
	); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreateBill(
		trip.ID, "Dinner", "2026-07-10", alice.ID,
		1000, "total", 0, "", []int64{event.ID},
	); err != nil {
		t.Fatal(err)
	}

	application, err := New(database)
	if err != nil {
		t.Fatal(err)
	}
	_, suggestions, err := application.calculateBalances(trip)
	if err != nil {
		t.Fatal(err)
	}
	if len(suggestions) != 1 ||
		suggestions[0].From.ID != bob.ID ||
		suggestions[0].To.ID != alice.ID ||
		suggestions[0].Cents != 500 {
		t.Fatalf("suggestions = %#v", suggestions)
	}

	if _, err := database.CreateTransfer(
		trip.ID, bob.ID, alice.ID, 500, "Done",
	); err != nil {
		t.Fatal(err)
	}
	balances, suggestions, err := application.calculateBalances(trip)
	if err != nil {
		t.Fatal(err)
	}
	if len(suggestions) != 0 {
		t.Fatalf("suggestions after transfer = %#v", suggestions)
	}
	for _, balance := range balances {
		if balance.Net != 0 {
			t.Fatalf("balance after transfer = %#v", balances)
		}
	}
}
