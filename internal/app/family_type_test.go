package app

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestChangeTogetherFamilyToSeparate(t *testing.T) {
	env := newHTTPEnv(t)
	trip, err := env.store.CreateTrip("Type trip", "2026-07-10", "2026-07-12", "EUR")
	if err != nil {
		t.Fatalf("create trip: %v", err)
	}
	family, err := env.store.CreateFamily(trip.ID, "Dupont", "together", 3)
	if err != nil {
		t.Fatalf("create family: %v", err)
	}
	base := "/en/t/" + trip.Token

	status, page := env.get(t, base+fmt.Sprintf("/families/%d/edit", family.ID))
	if status != http.StatusOK || !strings.Contains(page, "Change family type") {
		t.Fatalf("edit page: status = %d", status)
	}

	status, page = env.get(t, base+fmt.Sprintf("/families/%d/type/edit", family.ID))
	if status != http.StatusOK {
		t.Fatalf("type page: status = %d", status)
	}
	for _, text := range []string{"Change to separate family", "cannot be undone", "Continue", `value="Dupont"`} {
		if !strings.Contains(page, text) {
			t.Fatalf("type page misses %q:\n%s", text, page)
		}
	}

	status, location := env.post(t, base+fmt.Sprintf("/families/%d/type", family.ID), url.Values{
		"csrf":          {env.csrf},
		"member_name":   {"Marc", "Anne"},
		"member_weight": {"1", "2"},
	})
	if status != http.StatusSeeOther {
		t.Fatalf("split status = %d, want 303", status)
	}
	status, page = env.get(t, location)
	if status != http.StatusOK || !strings.Contains(page, "members pay separately") {
		t.Fatalf("family page after split: status = %d", status)
	}
	status, page = env.get(t, base+fmt.Sprintf("/families/%d/members/edit", family.ID))
	if status != http.StatusOK || !strings.Contains(page, "Marc") || !strings.Contains(page, "Anne") {
		t.Fatalf("members page after split: status = %d", status)
	}

	changed, err := env.store.GetFamily(family.ID)
	if err != nil {
		t.Fatalf("get family: %v", err)
	}
	if changed.PaymentMode != "separate" {
		t.Fatalf("family mode = %q", changed.PaymentMode)
	}
}

func TestChangeSeparateFamilyToTogether(t *testing.T) {
	env := newHTTPEnv(t)
	a := seedFixture(t, env.store, "A")

	status, page := env.get(t, a.path(fmt.Sprintf("/families/%d/type/edit", a.family.ID)))
	if status != http.StatusOK || !strings.Contains(page, "Change to together family") {
		t.Fatalf("type page: status = %d", status)
	}
	if !strings.Contains(page, "Member names") || !strings.Contains(page, "cannot be undone") {
		t.Fatalf("type page does not explain the loss:\n%s", page)
	}

	status, location := env.post(t, a.path(fmt.Sprintf("/families/%d/type", a.family.ID)), url.Values{
		"csrf": {env.csrf},
	})
	if status != http.StatusSeeOther {
		t.Fatalf("join status = %d, want 303", status)
	}
	status, page = env.get(t, location)
	if status != http.StatusOK || !strings.Contains(page, "family pays together") {
		t.Fatalf("family page after join: status = %d", status)
	}

	changed, err := env.store.GetFamily(a.family.ID)
	if err != nil {
		t.Fatalf("get family: %v", err)
	}
	if changed.PaymentMode != "together" || changed.MemberCount != 2 || changed.DefaultPayerID == 0 {
		t.Fatalf("family = %+v", changed)
	}
	bills, err := env.store.ListBills(a.trip.ID)
	if err != nil {
		t.Fatalf("list bills: %v", err)
	}
	if len(bills) != 1 || bills[0].PayerPersonID != changed.DefaultPayerID {
		t.Fatalf("bill payer = %+v", bills)
	}
	for _, person := range a.people {
		current, err := env.store.GetPerson(a.trip.ID, person.ID)
		if err != nil {
			t.Fatalf("get person: %v", err)
		}
		if current.DeletedAt == 0 {
			t.Fatalf("member %q still active", current.Name)
		}
	}
}
