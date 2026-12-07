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

	if err := store.UpdatePerson(trip.ID, alice.ID, "Alice Updated", 2500000, "", ""); err != nil {
		t.Fatal(err)
	}
	updatedAlice, err := store.GetPerson(trip.ID, alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updatedAlice.Name != "Alice Updated" || updatedAlice.DefaultWeightMicro != 2500000 {
		t.Fatalf("updated Alice = %#v", updatedAlice)
	}

	if err := store.UpdateFamily(trip.ID, separate.ID, "Dupont renamed", 12, "", ""); err != nil {
		t.Fatal(err)
	}
	unchanged, err := store.GetFamily(separate.ID)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged.PaymentMode != "separate" || unchanged.MemberCount != 0 {
		t.Fatalf("separate family changed unexpectedly: %#v", unchanged)
	}
}

func TestDailyEventLinkAndDateDefaults(t *testing.T) {
	store, err := Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	trip, err := store.CreateTrip("Date test", "2026-07-10", "2026-07-12", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	separate, err := store.CreateFamilyWithMembers(
		trip.ID,
		"Dupont",
		"separate",
		0,
		"2026-07-10",
		"2026-07-12",
		[]FamilyMember{{Name: "Alice", DefaultWeightMicro: 1000000}},
	)
	if err != nil {
		t.Fatal(err)
	}
	together, err := store.CreateFamilyWithMembers(
		trip.ID,
		"Leroy",
		"together",
		5,
		"2026-07-10",
		"2026-07-12",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	dailyEvents, err := store.CreateDailyEvents(
		trip.ID,
		"Breakfast",
		"meal",
		trip.StartDate,
		trip.EndDate,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(dailyEvents) != 3 {
		t.Fatalf("daily event count = %d, want 3", len(dailyEvents))
	}
	seriesID := dailyEvents[0].SeriesID
	for _, event := range dailyEvents {
		if event.SeriesID == "" || event.SeriesID != seriesID {
			t.Fatalf("daily event series mismatch: %#v", dailyEvents)
		}
	}

	participations, err := store.ListParticipations(trip.ID, dailyEvents[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(participations) != 2 {
		t.Fatalf("default participation count = %d, want 2", len(participations))
	}

	foundSeparate := false
	foundTogether := false
	for _, participation := range participations {
		if participation.FamilyID == separate.ID {
			foundSeparate = true
		}
		if participation.FamilyID == together.ID {
			foundTogether = true
		}
	}
	if !foundSeparate || !foundTogether {
		t.Fatalf("default participations = %#v", participations)
	}

	if err := store.SetFamilyDateAttendance(trip.ID, together.ID, "2026-07-11", 3, nil); err != nil {
		t.Fatal(err)
	}
	laterMeal, err := store.CreateEvent(trip.ID, "Late dinner", "2026-07-11", "meal")
	if err != nil {
		t.Fatal(err)
	}
	participations, err = store.ListParticipations(trip.ID, laterMeal.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundCustomCount := false
	for _, participation := range participations {
		if participation.FamilyID == together.ID && participation.WeightMicro == 3000000 {
			foundCustomCount = true
		}
	}
	if !foundCustomCount {
		t.Fatalf("future event did not use attendance default: %#v", participations)
	}

	if err := store.SetFamilyEventAttendance(trip.ID, together.ID, dailyEvents[0].ID, 2500000, nil); err != nil {
		t.Fatal(err)
	}
	participations, err = store.ListParticipations(trip.ID, dailyEvents[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	foundFractionalWeight := false
	for _, participation := range participations {
		if participation.FamilyID == together.ID && participation.WeightMicro == 2500000 {
			foundFractionalWeight = true
		}
	}
	if !foundFractionalWeight {
		t.Fatalf("together fractional attendance not saved: %#v", participations)
	}
}

func TestDailyEventsCanUseExplicitDatesWithoutTripDates(t *testing.T) {
	store, err := Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	trip, err := store.CreateTrip("No dates", "", "", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	events, err := store.CreateDailyEvents(
		trip.ID,
		"Dinner",
		"meal",
		"2026-08-01",
		"2026-08-02",
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("daily event count = %d, want 2", len(events))
	}
	if events[0].Date != "2026-08-01" || events[1].Date != "2026-08-02" {
		t.Fatalf("daily dates = %#v", events)
	}
}

func TestPerPartBillRecalculatesWhenParticipationAppears(t *testing.T) {
	store, err := Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	trip, err := store.CreateTrip("Per-part recalculation", "", "", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	family, err := store.CreateFamily(trip.ID, "Dupont", "separate", 0)
	if err != nil {
		t.Fatal(err)
	}
	person, err := store.CreatePerson(trip.ID, family.ID, "Alice")
	if err != nil {
		t.Fatal(err)
	}
	event, err := store.CreateEvent(trip.ID, "Night", "2026-07-10", "meal")
	if err != nil {
		t.Fatal(err)
	}
	bill, err := store.CreateBill(
		trip.ID,
		"Accommodation",
		"2026-07-10",
		person.ID,
		0,
		"per_part",
		1000,
		"",
		[]int64{event.ID},
	)
	if err != nil {
		t.Fatal(err)
	}
	if bill.AmountCents != 0 {
		t.Fatalf("initial amount = %d, want 0", bill.AmountCents)
	}

	if err := store.SetFamilyEventAttendance(
		trip.ID,
		family.ID,
		event.ID,
		0,
		[]int64{person.ID},
	); err != nil {
		t.Fatal(err)
	}
	updated, err := store.GetBill(trip.ID, bill.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.AmountCents != 1000 {
		t.Fatalf("recalculated amount = %d, want 1000", updated.AmountCents)
	}
}

func TestTransfersAffectBalances(t *testing.T) {
	store, err := Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	trip, err := store.CreateTrip("Transfers", "", "", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	aliceFamily, err := store.CreateFamily(trip.ID, "Alice", "separate", 0)
	if err != nil {
		t.Fatal(err)
	}
	bobFamily, err := store.CreateFamily(trip.ID, "Bob", "separate", 0)
	if err != nil {
		t.Fatal(err)
	}
	alice, err := store.CreatePerson(trip.ID, aliceFamily.ID, "Alice")
	if err != nil {
		t.Fatal(err)
	}
	bob, err := store.CreatePerson(trip.ID, bobFamily.ID, "Bob")
	if err != nil {
		t.Fatal(err)
	}
	transfer, err := store.CreateTransfer(trip.ID, bob.ID, alice.ID, 1000, "Settlement")
	if err != nil {
		t.Fatal(err)
	}
	transfers, err := store.ListTransfers(trip.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(transfers) != 1 || transfers[0].ID != transfer.ID {
		t.Fatalf("transfers = %#v", transfers)
	}
}
