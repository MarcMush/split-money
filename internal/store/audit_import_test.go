package store_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/MarcMush/split-money/internal/store"
)

func openAuditStore(t *testing.T) *store.Store {
	t.Helper()
	database, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	return database
}

func auditOldestFirst(t *testing.T, database *store.Store, tripID int64) []store.AuditRecord {
	t.Helper()
	records, err := database.ListAudit(tripID)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	ascending := make([]store.AuditRecord, len(records))
	for i, record := range records {
		ascending[len(records)-1-i] = record
	}
	return ascending
}

func seedAuditTrip(t *testing.T, database *store.Store) (store.Trip, store.Family, store.Family, store.Person, store.Event, store.Bill, store.Transfer) {
	t.Helper()
	trip, err := database.CreateTrip("Original", "2026-07-10", "2026-07-12", "EUR")
	if err != nil {
		t.Fatalf("create trip: %v", err)
	}
	household, err := database.CreateFamily(trip.ID, "Household", "together", 2)
	if err != nil {
		t.Fatalf("create family: %v", err)
	}
	friends, err := database.CreateFamily(trip.ID, "Friends", "separate", 0)
	if err != nil {
		t.Fatalf("create family: %v", err)
	}
	alice, err := database.CreatePerson(trip.ID, friends.ID, "Alice")
	if err != nil {
		t.Fatalf("create person: %v", err)
	}
	event, err := database.CreateEvent(trip.ID, "Dinner", "2026-07-10", "meal")
	if err != nil {
		t.Fatalf("create event: %v", err)
	}
	if err := database.SetParticipation(trip.ID, event.ID, []store.Participation{
		{TripID: trip.ID, EventID: event.ID, FamilyID: household.ID, WeightMicro: 2000000},
		{TripID: trip.ID, EventID: event.ID, FamilyID: friends.ID, PersonID: alice.ID, WeightMicro: 1000000},
	}); err != nil {
		t.Fatalf("set participation: %v", err)
	}
	bill, err := database.CreateBill(
		trip.ID, "Dinner bill", "2026-07-10", alice.ID, 4200, "total", 0, "", []int64{event.ID},
	)
	if err != nil {
		t.Fatalf("create bill: %v", err)
	}
	transfer, err := database.CreateTransfer(trip.ID, alice.ID, household.DefaultPayerID, 500, "refund")
	if err != nil {
		t.Fatalf("create transfer: %v", err)
	}
	if err := database.UpdateTrip(trip.ID, "Renamed", "2026-07-10", "2026-07-12", "EUR"); err != nil {
		t.Fatalf("update trip: %v", err)
	}
	return trip, household, friends, alice, event, bill, transfer
}

func TestImportAuditRebuildsTripAndEarlierStates(t *testing.T) {
	database := openAuditStore(t)
	trip, household, _, alice, event, bill, _ := seedAuditTrip(t, database)
	ascending := auditOldestFirst(t, database, trip.ID)

	full, err := database.ImportAudit(ascending)
	if err != nil {
		t.Fatalf("import full log: %v", err)
	}
	if full.Name != "Renamed" {
		t.Fatalf("imported name = %q, want Renamed", full.Name)
	}
	if full.Token == trip.Token || full.ReadToken == "" || full.ReadToken == trip.ReadToken {
		t.Fatalf("imported trip reused a token: %#v", full)
	}

	families, err := database.ListFamilies(full.ID)
	if err != nil {
		t.Fatalf("list families: %v", err)
	}
	if len(families) != 2 {
		t.Fatalf("families = %d, want 2", len(families))
	}
	importedHousehold := store.Family{}
	for _, family := range families {
		if family.Name == "Household" {
			importedHousehold = family
		}
	}
	if importedHousehold.ID == 0 || importedHousehold.MemberCount != 2 {
		t.Fatalf("household = %#v", importedHousehold)
	}
	payer, err := database.GetPerson(full.ID, importedHousehold.DefaultPayerID)
	if err != nil {
		t.Fatalf("default payer: %v", err)
	}
	if !payer.IsHouseholdPayer || payer.Name != "Household" {
		t.Fatalf("default payer = %#v", payer)
	}

	people, err := database.ListBillPayers(full.ID)
	if err != nil {
		t.Fatalf("list people: %v", err)
	}
	if len(people) != 2 {
		t.Fatalf("people = %d, want 2", len(people))
	}
	importedAlice := store.Person{}
	for _, person := range people {
		if person.Name == "Alice" {
			importedAlice = person
		}
	}
	if importedAlice.ID == 0 {
		t.Fatal("Alice was not restored")
	}
	_ = alice

	events, err := database.ListEvents(full.ID)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	if len(events) != 1 || events[0].Name != "Dinner" {
		t.Fatalf("events = %#v", events)
	}
	_ = event

	participations, err := database.ListParticipations(full.ID, events[0].ID)
	if err != nil {
		t.Fatalf("participations: %v", err)
	}
	totalWeight := int64(0)
	for _, participation := range participations {
		totalWeight += participation.WeightMicro
	}
	if len(participations) != 2 || totalWeight != 3000000 {
		t.Fatalf("participations = %#v, weight = %d", participations, totalWeight)
	}

	bills, err := database.ListBills(full.ID)
	if err != nil {
		t.Fatalf("list bills: %v", err)
	}
	if len(bills) != 1 || bills[0].AmountCents != 4200 {
		t.Fatalf("bills = %#v", bills)
	}
	_ = bill
	linkedEvents, err := database.ListBillEvents(full.ID, bills[0].ID)
	if err != nil {
		t.Fatalf("bill events: %v", err)
	}
	if len(linkedEvents) != 1 || linkedEvents[0] != events[0].ID {
		t.Fatalf("bill events = %#v", linkedEvents)
	}

	transfers, err := database.ListTransfers(full.ID)
	if err != nil {
		t.Fatalf("list transfers: %v", err)
	}
	if len(transfers) != 1 || transfers[0].AmountCents != 500 {
		t.Fatalf("transfers = %#v", transfers)
	}
	_ = household

	// An audit log exported before the transfer existed restores the earlier
	// state, even though later rows are still in the database.
	cut := len(ascending)
	for i, record := range ascending {
		if record.Action == "create" && record.EntityType == "transfer" {
			cut = i
			break
		}
	}
	earlier, err := database.ImportAudit(ascending[:cut])
	if err != nil {
		t.Fatalf("import earlier log: %v", err)
	}
	if earlier.Name != "Original" {
		t.Fatalf("earlier name = %q, want Original", earlier.Name)
	}
	earlierTransfers, err := database.ListTransfers(earlier.ID)
	if err != nil {
		t.Fatalf("earlier transfers: %v", err)
	}
	if len(earlierTransfers) != 0 {
		t.Fatalf("earlier transfers = %#v", earlierTransfers)
	}
	earlierBills, err := database.ListBills(earlier.ID)
	if err != nil {
		t.Fatalf("earlier bills: %v", err)
	}
	if len(earlierBills) != 1 {
		t.Fatalf("earlier bills = %#v", earlierBills)
	}

	// Editing a snapshot in the CSV changes the rebuilt trip.
	edited := make([]store.AuditRecord, len(ascending))
	copy(edited, ascending)
	changed := false
	for i := range edited {
		if edited[i].Action == "create" && edited[i].EntityType == "bill" {
			edited[i].AfterJSON = strings.Replace(edited[i].AfterJSON, `"AmountCents":4200`, `"AmountCents":9900`, 1)
			changed = edited[i].AfterJSON != ascending[i].AfterJSON
		}
	}
	if !changed {
		t.Fatal("bill snapshot was not edited")
	}
	modified, err := database.ImportAudit(edited)
	if err != nil {
		t.Fatalf("import modified log: %v", err)
	}
	modifiedBills, err := database.ListBills(modified.ID)
	if err != nil {
		t.Fatalf("modified bills: %v", err)
	}
	if len(modifiedBills) != 1 || modifiedBills[0].AmountCents != 9900 {
		t.Fatalf("modified bills = %#v", modifiedBills)
	}
}

func TestImportAuditReplaysDeleteAndRestore(t *testing.T) {
	database := openAuditStore(t)
	trip, _, _, alice, _, _, _ := seedAuditTrip(t, database)

	if err := database.SoftDelete(trip.ID, "person", alice.ID); err != nil {
		t.Fatalf("soft delete: %v", err)
	}
	deletedTrip, err := database.ImportAudit(auditOldestFirst(t, database, trip.ID))
	if err != nil {
		t.Fatalf("import deleted log: %v", err)
	}
	people, err := database.ListBillPayers(deletedTrip.ID)
	if err != nil {
		t.Fatalf("list people: %v", err)
	}
	if len(people) != 1 {
		t.Fatalf("people after delete = %d, want 1", len(people))
	}
	deleted, err := database.ListDeletedEntities(deletedTrip.ID)
	if err != nil {
		t.Fatalf("list deleted: %v", err)
	}
	if len(deleted) != 1 || deleted[0].EntityType != "person" || deleted[0].Name != "Alice" {
		t.Fatalf("deleted = %#v", deleted)
	}

	if err := database.Restore(trip.ID, "person", alice.ID); err != nil {
		t.Fatalf("restore: %v", err)
	}
	restoredTrip, err := database.ImportAudit(auditOldestFirst(t, database, trip.ID))
	if err != nil {
		t.Fatalf("import restored log: %v", err)
	}
	people, err = database.ListBillPayers(restoredTrip.ID)
	if err != nil {
		t.Fatalf("list people: %v", err)
	}
	if len(people) != 2 {
		t.Fatalf("people after restore = %d, want 2", len(people))
	}
	deleted, err = database.ListDeletedEntities(restoredTrip.ID)
	if err != nil {
		t.Fatalf("list deleted: %v", err)
	}
	if len(deleted) != 0 {
		t.Fatalf("deleted after restore = %#v", deleted)
	}
}

func TestImportAuditRejectsInvalidRows(t *testing.T) {
	database := openAuditStore(t)
	if _, err := database.ImportAudit(nil); err == nil {
		t.Fatal("empty log was accepted")
	}
	if _, err := database.ImportAudit([]store.AuditRecord{
		{Action: "create", EntityType: "trip", EntityID: 1, AfterJSON: "not json"},
	}); err == nil {
		t.Fatal("invalid trip snapshot was accepted")
	}
	if _, err := database.ImportAudit([]store.AuditRecord{
		{Action: "create", EntityType: "unicorn", EntityID: 1, AfterJSON: "{}"},
	}); err == nil {
		t.Fatal("unknown entity type was accepted")
	}
}
