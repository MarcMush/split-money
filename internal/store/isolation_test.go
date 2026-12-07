package store

import "testing"

func TestCrossTripReferencesAreRejected(t *testing.T) {
	store, err := Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	tripA, err := store.CreateTrip("Trip A", "2026-07-10", "2026-07-12", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	tripB, err := store.CreateTrip("Trip B", "2026-07-10", "2026-07-12", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	familyA, err := store.CreateFamily(tripA.ID, "Family A", "separate", 0)
	if err != nil {
		t.Fatal(err)
	}
	familyB, err := store.CreateFamily(tripB.ID, "Family B", "separate", 0)
	if err != nil {
		t.Fatal(err)
	}
	alice, err := store.CreatePerson(tripA.ID, familyA.ID, "Alice")
	if err != nil {
		t.Fatal(err)
	}
	bob, err := store.CreatePerson(tripB.ID, familyB.ID, "Bob")
	if err != nil {
		t.Fatal(err)
	}
	eventA, err := store.CreateEvent(tripA.ID, "Dinner", "2026-07-10", "meal")
	if err != nil {
		t.Fatal(err)
	}
	eventB, err := store.CreateEvent(tripB.ID, "Lunch", "2026-07-10", "meal")
	if err != nil {
		t.Fatal(err)
	}

	if err := store.UpdateFamily(tripB.ID, familyA.ID, "Hijacked", 0, "", ""); err == nil {
		t.Fatal("family of another trip could be updated")
	}
	family, err := store.GetFamily(familyA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if family.Name != "Family A" {
		t.Fatalf("family name changed to %q", family.Name)
	}

	if _, err := store.CreateBill(
		tripA.ID, "Foreign payer", "2026-07-10", bob.ID, 100, "total", 0, "", []int64{eventA.ID},
	); err == nil {
		t.Fatal("bill with a payer from another trip was accepted")
	}
	if _, err := store.CreateBill(
		tripA.ID, "Foreign event", "2026-07-10", alice.ID, 100, "total", 0, "", []int64{eventB.ID},
	); err == nil {
		t.Fatal("bill linked to an event of another trip was accepted")
	}
	if _, err := store.CreateTransfer(tripA.ID, alice.ID, bob.ID, 100, ""); err == nil {
		t.Fatal("transfer between people of different trips was accepted")
	}
	if err := store.SetParticipation(tripA.ID, eventB.ID, nil); err == nil {
		t.Fatal("participation for an event of another trip was accepted")
	}
	if err := store.SoftDelete(tripA.ID, "family", familyB.ID); err == nil {
		t.Fatal("family of another trip could be deleted")
	}
}
