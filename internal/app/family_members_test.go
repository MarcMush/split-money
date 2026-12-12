package app

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestSaveFamilyMembersSavesAllRows(t *testing.T) {
	env := newHTTPEnv(t)
	a := seedFixture(t, env.store, "A")

	status, page := env.get(t, a.path(fmt.Sprintf("/families/%d/members/edit", a.family.ID)))
	if status != http.StatusOK {
		t.Fatalf("members page: status = %d", status)
	}
	for _, text := range []string{"Alice", "Bob", "Add person", `type="submit"`} {
		if !strings.Contains(page, text) {
			t.Fatalf("members page misses %q", text)
		}
	}

	status, location := env.post(t, a.path(fmt.Sprintf("/families/%d/members", a.family.ID)), url.Values{
		"csrf":           {env.csrf},
		"person_id":      {"", strconv.FormatInt(a.people[0].ID, 10)},
		"name":           {"Chloe", "Alice"},
		"default_weight": {"2", "3"},
		"arrival_date":   {"2026-07-10", "2026-07-10"},
		"departure_date": {"2026-07-12", "2026-07-12"},
	})
	if status != http.StatusSeeOther {
		t.Fatalf("save status = %d, want 303", status)
	}
	if !strings.HasSuffix(location, fmt.Sprintf("/families/%d/members/edit", a.family.ID)) {
		t.Fatalf("location = %q", location)
	}

	people, err := env.store.ListNamedPeople(a.trip.ID)
	if err != nil {
		t.Fatalf("list people: %v", err)
	}
	if len(people) != 2 {
		t.Fatalf("people count = %d, want 2", len(people))
	}
	if people[0].Name != "Alice" || people[0].DefaultWeightMicro != 3000000 {
		t.Fatalf("first person = %+v", people[0])
	}
	if people[1].Name != "Chloe" || people[1].DefaultWeightMicro != 2000000 {
		t.Fatalf("second person = %+v", people[1])
	}

	deleted, err := env.store.GetPerson(a.trip.ID, a.people[1].ID)
	if err != nil {
		t.Fatalf("get removed person: %v", err)
	}
	if deleted.DeletedAt == 0 {
		t.Fatal("removed member is still active")
	}
}
