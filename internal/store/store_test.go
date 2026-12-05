package store

import (
	"testing"
)

func TestFamilyTypesAndBillPayers(t *testing.T) {
	store, err := Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	trip, err := store.CreateTrip("Family test", "2026-07-10", "2026-07-12", "EUR")
	if err != nil {
		t.Fatal(err)
	}

	separate, err := store.CreateFamily(trip.ID, "Dupont", "separate", 0)
	if err != nil {
		t.Fatal(err)
	}
	together, err := store.CreateFamily(trip.ID, "Leroy", "together", 5)
	if err != nil {
		t.Fatal(err)
	}

	alice, err := store.CreatePerson(trip.ID, separate.ID, "Alice")
	if err != nil {
		t.Fatal(err)
	}
	bob, err := store.CreatePerson(trip.ID, separate.ID, "Bob")
	if err != nil {
		t.Fatal(err)
	}

	named, err := store.ListNamedPeople(trip.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(named) != 2 || named[0].Name != "Alice" || named[1].Name != "Bob" {
		t.Fatalf("named people = %#v, want Alice and Bob", named)
	}

	payers, err := store.ListBillPayers(trip.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(payers) != 3 {
		t.Fatalf("bill payer count = %d, want 3", len(payers))
	}

	if together.MemberCount != 5 {
		t.Fatalf("together member count = %d, want 5", together.MemberCount)
	}
	if together.DefaultPayerID == 0 {
		t.Fatal("together family should have a household payer")
	}
	if alice.IsHouseholdPayer || bob.IsHouseholdPayer {
		t.Fatal("separate family members must not be household payers")
	}
}
