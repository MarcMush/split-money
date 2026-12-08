package backup_test

import (
	"strings"
	"testing"

	"github.com/MarcMush/split-money/internal/backup"
	"github.com/MarcMush/split-money/internal/store"
)

func TestAuditCSVRoundTrip(t *testing.T) {
	records := []store.AuditRecord{
		{
			ID: 1, CreatedAt: 100, Action: "create", EntityType: "trip", EntityID: 1, Actor: "shared-link",
			AfterJSON: `{"Name":"Summer, \"fun\"","Currency":"EUR"}`,
		},
		{
			ID: 2, CreatedAt: 200, Action: "update", EntityType: "bill", EntityID: 3, Actor: "shared-link",
			BeforeJSON: `{"AmountCents":4200}`,
			AfterJSON:  `{"AmountCents":9900,"Note":"first line` + "\n" + `second line"}`,
		},
	}

	content, err := backup.WriteAudit(records)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if !strings.HasPrefix(string(content), "id,created_at,action,entity_type,entity_id,actor,before_json,after_json") {
		t.Fatalf("unexpected header:\n%s", content)
	}

	decoded, err := backup.ReadAudit(append(content, '\n'))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(decoded) != len(records) {
		t.Fatalf("records = %d, want %d", len(decoded), len(records))
	}
	for i, want := range records {
		got := decoded[i]
		if got.ID != want.ID || got.CreatedAt != want.CreatedAt ||
			got.Action != want.Action || got.EntityType != want.EntityType ||
			got.EntityID != want.EntityID || got.Actor != want.Actor ||
			got.BeforeJSON != want.BeforeJSON || got.AfterJSON != want.AfterJSON {
			t.Fatalf("record %d = %#v, want %#v", i, got, want)
		}
	}

	if _, err := backup.ReadAudit([]byte("not,a,valid\nheader,row\n")); err == nil {
		t.Fatal("invalid header was accepted")
	}
	if _, err := backup.ReadAudit([]byte("id,created_at,action,entity_type,entity_id,actor,before_json,after_json\n1,2,create\n")); err == nil {
		t.Fatal("short row was accepted")
	}
}
