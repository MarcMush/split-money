package store_test

import (
	"strings"
	"testing"
)

func TestSyncAppVersionWritesOneRowPerTrip(t *testing.T) {
	database := openAuditStore(t)
	first, err := database.CreateTrip("First", "2026-07-10", "2026-07-12", "EUR")
	if err != nil {
		t.Fatalf("create trip: %v", err)
	}
	second, err := database.CreateTrip("Second", "2026-08-01", "2026-08-03", "EUR")
	if err != nil {
		t.Fatalf("create trip: %v", err)
	}

	if err := database.SyncAppVersion("0.0.4", 1); err != nil {
		t.Fatalf("sync version: %v", err)
	}
	for _, trip := range []struct {
		name string
		id   int64
	}{{"First", first.ID}, {"Second", second.ID}} {
		records := auditOldestFirst(t, database, trip.id)
		if len(records) != 2 {
			t.Fatalf("%s: %d audit rows, want 2", trip.name, len(records))
		}
		version := records[len(records)-1]
		if version.EntityType != "version" || version.Action != "update" || version.Actor != "system" {
			t.Fatalf("%s: version row = %+v", trip.name, version)
		}
		if version.EntityID != 0 {
			t.Fatalf("%s: version entity id = %d, want 0", trip.name, version.EntityID)
		}
		if !strings.Contains(version.AfterJSON, `"app":"0.0.4"`) || !strings.Contains(version.AfterJSON, `"format":1`) {
			t.Fatalf("%s: version after = %s", trip.name, version.AfterJSON)
		}
	}

	// The same version writes nothing.
	if err := database.SyncAppVersion("0.0.4", 1); err != nil {
		t.Fatalf("sync version again: %v", err)
	}
	if got := len(auditOldestFirst(t, database, first.ID)); got != 2 {
		t.Fatalf("same version wrote a row: %d rows", got)
	}

	// A new version writes one more row, with the old version before it.
	if err := database.SyncAppVersion("0.0.5", 2); err != nil {
		t.Fatalf("sync new version: %v", err)
	}
	records := auditOldestFirst(t, database, first.ID)
	if len(records) != 3 {
		t.Fatalf("new version: %d audit rows, want 3", len(records))
	}
	last := records[len(records)-1]
	if !strings.Contains(last.BeforeJSON, `"app":"0.0.4"`) || !strings.Contains(last.AfterJSON, `"app":"0.0.5"`) {
		t.Fatalf("version change row = %s -> %s", last.BeforeJSON, last.AfterJSON)
	}
}
