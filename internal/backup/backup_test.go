package backup_test

import (
	"archive/zip"
	"bytes"
	"path/filepath"
	"testing"

	"github.com/MarcMush/split-money/internal/backup"
	"github.com/MarcMush/split-money/internal/store"
)

func TestManifestRoundTrip(t *testing.T) {
	data := store.BackupData{Trip: store.Trip{
		Name: "Trip", StartDate: "2026-07-10", EndDate: "2026-07-12", Currency: "EUR",
	}}
	archive, err := backup.Write(data, "v0.0.4")
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	decoded, manifest, err := backup.Read(archive)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if decoded.Trip.Name != "Trip" {
		t.Fatalf("trip name = %q", decoded.Trip.Name)
	}
	if manifest.Format != backup.Format {
		t.Fatalf("manifest format = %d, want %d", manifest.Format, backup.Format)
	}
	if manifest.App != "v0.0.4" {
		t.Fatalf("manifest app = %q", manifest.App)
	}
}

func TestMissingManifestIsFormatOne(t *testing.T) {
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	file, err := archive.Create("trip.csv")
	if err != nil {
		t.Fatalf("create file: %v", err)
	}
	if _, err := file.Write([]byte("name,start_date,end_date,currency\nTrip,2026-07-10,2026-07-12,EUR\n")); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if err := archive.Close(); err != nil {
		t.Fatalf("close archive: %v", err)
	}

	decoded, manifest, err := backup.Read(buffer.Bytes())
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if manifest.Format != 1 || manifest.App != "" {
		t.Fatalf("manifest = %+v, want format 1 and no app", manifest)
	}
	if decoded.Trip.Name != "Trip" {
		t.Fatalf("trip name = %q", decoded.Trip.Name)
	}
}

func TestRoundTrip(t *testing.T) {
	database, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer database.Close()

	trip, err := database.CreateTrip("Summer", "2026-07-10", "2026-07-12", "EUR")
	if err != nil {
		t.Fatalf("create trip: %v", err)
	}
	if _, err := database.CreateFamily(trip.ID, "Household", "together", 3); err != nil {
		t.Fatalf("create family: %v", err)
	}
	separate, err := database.CreateFamily(trip.ID, "Friends", "separate", 0)
	if err != nil {
		t.Fatalf("create family: %v", err)
	}
	alice, err := database.CreatePerson(trip.ID, separate.ID, "Alice")
	if err != nil {
		t.Fatalf("create person: %v", err)
	}
	bob, err := database.CreatePerson(trip.ID, separate.ID, "Bob")
	if err != nil {
		t.Fatalf("create person: %v", err)
	}
	event, err := database.CreateEvent(trip.ID, "Dinner", "2026-07-10", "meal")
	if err != nil {
		t.Fatalf("create event: %v", err)
	}
	if err := database.SetFamilyEventAttendance(trip.ID, separate.ID, event.ID, 0, []int64{alice.ID}); err != nil {
		t.Fatalf("set attendance: %v", err)
	}
	if _, err := database.CreateBill(
		trip.ID, "Dinner bill", "2026-07-10", alice.ID, 4200, "total", 0, "", []int64{event.ID},
	); err != nil {
		t.Fatalf("create bill: %v", err)
	}
	if _, err := database.CreateTransfer(trip.ID, bob.ID, alice.ID, 500, "refund"); err != nil {
		t.Fatalf("create transfer: %v", err)
	}

	data, err := database.ExportBackup(trip.ID)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	archive, err := backup.Write(data, "v0.0.1")
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	decoded, _, err := backup.Read(archive)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	imported, err := database.ImportBackup(decoded)
	if err != nil {
		t.Fatalf("import: %v", err)
	}

	if imported.Token == trip.Token || imported.ReadToken == "" || imported.ReadToken == trip.ReadToken {
		t.Fatalf("imported trip reused a token: %#v", imported)
	}

	families, err := database.ListFamilies(imported.ID)
	if err != nil {
		t.Fatalf("list families: %v", err)
	}
	if len(families) != 2 {
		t.Fatalf("families = %d, want 2", len(families))
	}
	for _, family := range families {
		if family.PaymentMode != "together" {
			continue
		}
		payer, err := database.GetPerson(imported.ID, family.DefaultPayerID)
		if err != nil {
			t.Fatalf("default payer: %v", err)
		}
		if payer.Name != family.Name {
			t.Fatalf("default payer %q, want %q", payer.Name, family.Name)
		}
	}

	people, err := database.ListNamedPeople(imported.ID)
	if err != nil {
		t.Fatalf("list people: %v", err)
	}
	if len(people) != 2 {
		t.Fatalf("people = %d, want 2", len(people))
	}

	bills, err := database.ListBills(imported.ID)
	if err != nil {
		t.Fatalf("list bills: %v", err)
	}
	if len(bills) != 1 || bills[0].AmountCents != 4200 {
		t.Fatalf("bills = %#v", bills)
	}
	eventIDs, err := database.ListBillEvents(imported.ID, bills[0].ID)
	if err != nil {
		t.Fatalf("bill events: %v", err)
	}
	if len(eventIDs) != 1 {
		t.Fatalf("bill events = %v", eventIDs)
	}
	participations, err := database.ListParticipations(imported.ID, eventIDs[0])
	if err != nil {
		t.Fatalf("participations: %v", err)
	}
	if len(participations) != len(data.Participations) {
		t.Fatalf("participations = %d, want %d", len(participations), len(data.Participations))
	}

	transfers, err := database.ListTransfers(imported.ID)
	if err != nil {
		t.Fatalf("list transfers: %v", err)
	}
	if len(transfers) != 1 || transfers[0].AmountCents != 500 {
		t.Fatalf("transfers = %#v", transfers)
	}

	original, err := database.ListBills(trip.ID)
	if err != nil {
		t.Fatalf("original bills: %v", err)
	}
	if len(original) != 1 {
		t.Fatalf("original trip changed: %#v", original)
	}
}
