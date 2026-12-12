package app

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestBillPageShowsAndEditsBill(t *testing.T) {
	env := newHTTPEnv(t)
	a := seedFixture(t, env.store, "A")

	status, list := env.get(t, a.path("/bills"))
	if status != http.StatusOK {
		t.Fatalf("bills status = %d", status)
	}
	link := fmt.Sprintf("/en/t/%s/bills/%d", a.trip.Token, a.bill.ID)
	if !strings.Contains(list, link) {
		t.Fatalf("bill list does not link to %q", link)
	}

	status, page := env.get(t, a.path(fmt.Sprintf("/bills/%d", a.bill.ID)))
	if status != http.StatusOK {
		t.Fatalf("bill page status = %d", status)
	}
	for _, want := range []string{
		`value="A bill"`,
		`value="10.00"`,
		`value="2026-07-10"`,
		fmt.Sprintf("/bills/%d/update", a.bill.ID),
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("bill page does not contain %q", want)
		}
	}

	if status, _ := env.get(t, a.path("/bills/999999")); status != http.StatusNotFound {
		t.Fatalf("unknown bill status = %d, want 404", status)
	}

	secondEvent, err := env.store.CreateEvent(a.trip.ID, "A second dinner", "2026-07-11", "meal")
	if err != nil {
		t.Fatalf("create event: %v", err)
	}
	if err := env.store.SetFamilyEventAttendance(
		a.trip.ID, a.family.ID, secondEvent.ID, 0, []int64{a.person().ID},
	); err != nil {
		t.Fatalf("set attendance: %v", err)
	}

	status, location := env.post(t, a.path(fmt.Sprintf("/bills/%d/update", a.bill.ID)), url.Values{
		"description":     {"Edited bill"},
		"bill_date":       {"2026-07-11"},
		"payer_person_id": {fmt.Sprint(a.people[1].ID)},
		"amount":          {"12.50"},
		"amount_mode":     {"per_part"},
		"note":            {"Split per part"},
		"events":          {fmt.Sprint(secondEvent.ID)},
		"csrf":            {env.csrf},
	})
	if status != http.StatusSeeOther {
		t.Fatalf("update status = %d, want 303", status)
	}
	if location != a.path(fmt.Sprintf("/bills/%d", a.bill.ID)) {
		t.Fatalf("location = %q", location)
	}

	bill, err := env.store.GetBill(a.trip.ID, a.bill.ID)
	if err != nil {
		t.Fatalf("get bill: %v", err)
	}
	if bill.Description != "Edited bill" || bill.BillDate != "2026-07-11" ||
		bill.PayerPersonID != a.people[1].ID || bill.Note != "Split per part" {
		t.Fatalf("bill fields = %#v", bill)
	}
	// One participant on the new event, so 12.50 per part makes a 12.50 bill.
	if bill.AmountMode != "per_part" || bill.UnitAmountCents != 1250 || bill.AmountCents != 1250 {
		t.Fatalf("per-part amounts = %#v", bill)
	}

	eventIDs, err := env.store.ListBillEvents(a.trip.ID, a.bill.ID)
	if err != nil {
		t.Fatalf("bill events: %v", err)
	}
	if len(eventIDs) != 1 || eventIDs[0] != secondEvent.ID {
		t.Fatalf("bill events = %v, want [%d]", eventIDs, secondEvent.ID)
	}

	records, err := env.store.ListAudit(a.trip.ID)
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	audited := false
	for _, record := range records {
		if record.Action == "update" && record.EntityType == "bill" && record.EntityID == a.bill.ID {
			audited = true
			if record.BeforeJSON == "" || record.AfterJSON == "" {
				t.Fatalf("bill update has no before/after snapshot: %#v", record)
			}
		}
	}
	if !audited {
		t.Fatal("bill update is not in the audit log")
	}
}

func TestBillPageShowsEachPersonsShare(t *testing.T) {
	env := newHTTPEnv(t)
	a := seedFixture(t, env.store, "A")

	// Bob takes two parts for Alice's one, so 10.00 splits into 6.67 and 3.33.
	if err := env.store.UpdatePerson(a.trip.ID, a.people[1].ID, a.people[1].Name, 2000000, "", ""); err != nil {
		t.Fatalf("set weight: %v", err)
	}
	if err := env.store.SetFamilyEventAttendance(
		a.trip.ID, a.family.ID, a.event.ID, 0, []int64{a.people[0].ID, a.people[1].ID},
	); err != nil {
		t.Fatalf("set attendance: %v", err)
	}

	status, page := env.get(t, a.path(fmt.Sprintf("/bills/%d", a.bill.ID)))
	if status != http.StatusOK {
		t.Fatalf("bill page status = %d", status)
	}
	for _, want := range []string{"Who pays this bill", "A Alice", "A Bob", "3.33", "6.67"} {
		if !strings.Contains(page, want) {
			t.Fatalf("bill page does not contain %q", want)
		}
	}
	if strings.Contains(page, "No one is assigned to this bill") {
		t.Fatal("bill page says that no one is assigned")
	}
}

func TestBillPageIsASummaryForReadOnlyLink(t *testing.T) {
	env := newHTTPEnv(t)
	a := seedFixture(t, env.store, "A")

	status, body := env.get(t, "/en/t/"+a.trip.ReadToken+fmt.Sprintf("/bills/%d", a.bill.ID))
	if status != http.StatusOK {
		t.Fatalf("read-only bill page status = %d", status)
	}
	if strings.Contains(body, "/update") || strings.Contains(body, "/delete") {
		t.Fatal("read-only bill page shows editing controls")
	}
	for _, want := range []string{"A bill", "10.00", "A Alice", "A dinner", "Who pays this bill"} {
		if !strings.Contains(body, want) {
			t.Fatalf("read-only bill page does not show %q", want)
		}
	}
}
