package store_test

import (
	"path/filepath"
	"testing"

	"github.com/MarcMush/split-money/internal/backup"
	"github.com/MarcMush/split-money/internal/store"
)

func openStore(t *testing.T) *store.Store {
	t.Helper()
	database, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	return database
}

func findEvent(t *testing.T, database *store.Store, tripID int64, name string) store.Event {
	t.Helper()
	events, err := database.ListEvents(tripID)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	for _, event := range events {
		if event.Name == name {
			return event
		}
	}
	t.Fatalf("event %q not found", name)
	return store.Event{}
}

// rebuildAudit imports the audit log of a trip the same way a user would.
func rebuildAudit(t *testing.T, database *store.Store, tripID int64) store.Trip {
	t.Helper()
	records, err := database.ListAudit(tripID)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	for left, right := 0, len(records)-1; left < right; left, right = left+1, right-1 {
		records[left], records[right] = records[right], records[left]
	}
	content, err := backup.WriteAudit(records)
	if err != nil {
		t.Fatalf("write audit: %v", err)
	}
	parsed, err := backup.ReadAudit(content)
	if err != nil {
		t.Fatalf("read audit: %v", err)
	}
	imported, err := database.ImportAudit(parsed)
	if err != nil {
		t.Fatalf("import audit: %v", err)
	}
	return imported
}

func TestSplitFamily(t *testing.T) {
	database := openStore(t)
	trip, err := database.CreateTrip("Trip", "2026-07-10", "2026-07-12", "EUR")
	if err != nil {
		t.Fatalf("create trip: %v", err)
	}
	family, err := database.CreateFamily(trip.ID, "Dupont", "together", 4)
	if err != nil {
		t.Fatalf("create family: %v", err)
	}
	event, err := database.CreateEvent(trip.ID, "Dinner", "2026-07-10", "meal")
	if err != nil {
		t.Fatalf("create event: %v", err)
	}
	if err := database.SetFamilyEventAttendance(trip.ID, family.ID, event.ID, 4000000, nil); err != nil {
		t.Fatalf("set attendance: %v", err)
	}
	if _, err := database.CreateBill(
		trip.ID, "Dinner bill", "2026-07-10", family.DefaultPayerID, 4000, "per_part", 1000, "", []int64{event.ID},
	); err != nil {
		t.Fatalf("create bill: %v", err)
	}

	err = database.SplitFamily(trip.ID, family.ID, []store.FamilyMember{
		{Name: "Marc", DefaultWeightMicro: 1000000},
		{Name: "Anne", DefaultWeightMicro: 2000000},
	})
	if err != nil {
		t.Fatalf("split family: %v", err)
	}

	changed, err := database.GetFamily(family.ID)
	if err != nil {
		t.Fatalf("get family: %v", err)
	}
	if changed.PaymentMode != "separate" || changed.MemberCount != 0 || changed.DefaultPayerID != 0 {
		t.Fatalf("family = %+v", changed)
	}
	people, err := database.ListNamedPeople(trip.ID)
	if err != nil {
		t.Fatalf("list people: %v", err)
	}
	if len(people) != 2 || people[0].Name != "Anne" || people[1].Name != "Marc" {
		t.Fatalf("people = %+v", people)
	}
	if people[1].ID != family.DefaultPayerID {
		t.Fatalf("first member did not keep the payer person")
	}
	participations, err := database.ListParticipations(trip.ID, event.ID)
	if err != nil {
		t.Fatalf("list participations: %v", err)
	}
	total := int64(0)
	for _, participation := range participations {
		if participation.PersonID == 0 {
			t.Fatalf("family row still present: %+v", participation)
		}
		total += participation.WeightMicro
	}
	if len(participations) != 2 || total != 3000000 {
		t.Fatalf("participations = %+v", participations)
	}
	bills, err := database.ListBills(trip.ID)
	if err != nil {
		t.Fatalf("list bills: %v", err)
	}
	if len(bills) != 1 || bills[0].AmountCents != 3000 {
		t.Fatalf("bills = %+v", bills)
	}
}

func TestJoinFamily(t *testing.T) {
	database := openStore(t)
	trip, err := database.CreateTrip("Trip", "2026-07-10", "2026-07-12", "EUR")
	if err != nil {
		t.Fatalf("create trip: %v", err)
	}
	family, err := database.CreateFamily(trip.ID, "Dupont", "separate", 0)
	if err != nil {
		t.Fatalf("create family: %v", err)
	}
	alice, err := database.CreatePerson(trip.ID, family.ID, "Alice")
	if err != nil {
		t.Fatalf("create Alice: %v", err)
	}
	bob, err := database.CreatePerson(trip.ID, family.ID, "Bob")
	if err != nil {
		t.Fatalf("create Bob: %v", err)
	}
	event, err := database.CreateEvent(trip.ID, "Dinner", "2026-07-10", "meal")
	if err != nil {
		t.Fatalf("create event: %v", err)
	}
	if err := database.SetFamilyEventAttendance(trip.ID, family.ID, event.ID, 0, []int64{alice.ID, bob.ID}); err != nil {
		t.Fatalf("set attendance: %v", err)
	}
	if _, err := database.CreateBill(
		trip.ID, "Dinner bill", "2026-07-10", alice.ID, 2500, "total", 0, "", []int64{event.ID},
	); err != nil {
		t.Fatalf("create bill: %v", err)
	}

	if err := database.JoinFamily(trip.ID, family.ID); err != nil {
		t.Fatalf("join family: %v", err)
	}

	changed, err := database.GetFamily(family.ID)
	if err != nil {
		t.Fatalf("get family: %v", err)
	}
	if changed.PaymentMode != "together" || changed.MemberCount != 2 || changed.DefaultPayerID == 0 {
		t.Fatalf("family = %+v", changed)
	}
	participations, err := database.ListParticipations(trip.ID, event.ID)
	if err != nil {
		t.Fatalf("list participations: %v", err)
	}
	if len(participations) != 1 || participations[0].PersonID != 0 || participations[0].WeightMicro != 2000000 {
		t.Fatalf("participations = %+v", participations)
	}
	bills, err := database.ListBills(trip.ID)
	if err != nil {
		t.Fatalf("list bills: %v", err)
	}
	if len(bills) != 1 || bills[0].PayerPersonID != changed.DefaultPayerID {
		t.Fatalf("bill payer = %+v", bills)
	}
	for _, person := range []store.Person{alice, bob} {
		current, err := database.GetPerson(trip.ID, person.ID)
		if err != nil {
			t.Fatalf("get person: %v", err)
		}
		if current.DeletedAt == 0 {
			t.Fatalf("member %q still active", current.Name)
		}
	}

	imported := rebuildAudit(t, database, trip.ID)
	families, err := database.ListFamilies(imported.ID)
	if err != nil {
		t.Fatalf("list rebuilt families: %v", err)
	}
	if len(families) != 1 || families[0].PaymentMode != "together" || families[0].MemberCount != 2 {
		t.Fatalf("rebuilt family = %+v", families)
	}
	rebuiltEvent := findEvent(t, database, imported.ID, "Dinner")
	participations, err = database.ListParticipations(imported.ID, rebuiltEvent.ID)
	if err != nil {
		t.Fatalf("list rebuilt participations: %v", err)
	}
	if len(participations) != 1 || participations[0].WeightMicro != 2000000 {
		t.Fatalf("rebuilt participations = %+v", participations)
	}
	rebuiltBills, err := database.ListBills(imported.ID)
	if err != nil {
		t.Fatalf("list rebuilt bills: %v", err)
	}
	if len(rebuiltBills) != 1 {
		t.Fatalf("rebuilt bills = %+v", rebuiltBills)
	}
	payer, err := database.GetPerson(imported.ID, rebuiltBills[0].PayerPersonID)
	if err != nil || payer.Name != "Dupont" || !payer.IsHouseholdPayer {
		t.Fatalf("rebuilt bill payer = %+v (%v)", payer, err)
	}
}

func TestFamilyTypeChangeRebuildsFromAudit(t *testing.T) {
	database := openStore(t)
	trip, err := database.CreateTrip("Trip", "2026-07-10", "2026-07-12", "EUR")
	if err != nil {
		t.Fatalf("create trip: %v", err)
	}
	family, err := database.CreateFamily(trip.ID, "Dupont", "together", 2)
	if err != nil {
		t.Fatalf("create family: %v", err)
	}
	event, err := database.CreateEvent(trip.ID, "Dinner", "2026-07-10", "meal")
	if err != nil {
		t.Fatalf("create event: %v", err)
	}
	if err := database.SetFamilyEventAttendance(trip.ID, family.ID, event.ID, 2000000, nil); err != nil {
		t.Fatalf("set attendance: %v", err)
	}
	if _, err := database.CreateBill(
		trip.ID, "Dinner bill", "2026-07-10", family.DefaultPayerID, 2000, "per_part", 1000, "", []int64{event.ID},
	); err != nil {
		t.Fatalf("create bill: %v", err)
	}
	if err := database.SplitFamily(trip.ID, family.ID, []store.FamilyMember{
		{Name: "Marc", DefaultWeightMicro: 1000000},
		{Name: "Anne", DefaultWeightMicro: 3000000},
	}); err != nil {
		t.Fatalf("split family: %v", err)
	}

	imported := rebuildAudit(t, database, trip.ID)
	families, err := database.ListFamilies(imported.ID)
	if err != nil {
		t.Fatalf("list families: %v", err)
	}
	if len(families) != 1 || families[0].PaymentMode != "separate" || families[0].MemberCount != 0 {
		t.Fatalf("rebuilt families = %+v", families)
	}
	people, err := database.ListNamedPeople(imported.ID)
	if err != nil {
		t.Fatalf("list people: %v", err)
	}
	if len(people) != 2 || people[0].Name != "Anne" || people[1].Name != "Marc" {
		t.Fatalf("rebuilt people = %+v", people)
	}
	rebuiltEvent := findEvent(t, database, imported.ID, "Dinner")
	participations, err := database.ListParticipations(imported.ID, rebuiltEvent.ID)
	if err != nil {
		t.Fatalf("list participations: %v", err)
	}
	total := int64(0)
	for _, participation := range participations {
		total += participation.WeightMicro
	}
	if len(participations) != 2 || total != 4000000 {
		t.Fatalf("rebuilt participations = %+v", participations)
	}
	bills, err := database.ListBills(imported.ID)
	if err != nil {
		t.Fatalf("list bills: %v", err)
	}
	if len(bills) != 1 || bills[0].AmountCents != 4000 {
		t.Fatalf("rebuilt bills = %+v", bills)
	}
}
