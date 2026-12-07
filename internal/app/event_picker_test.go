package app

import (
	"testing"

	"github.com/MarcMush/split-money/internal/store"
)

func TestBuildEventPickersGroupsSeries(t *testing.T) {
	events := []store.Event{
		{ID: 1, Name: "Breakfast", SeriesID: "breakfast"},
		{ID: 2, Name: "Lunch", SeriesID: "lunch"},
		{ID: 3, Name: "Breakfast", SeriesID: "breakfast"},
		{ID: 4, Name: "Museum"},
	}

	pickers := buildEventPickers(events)
	if len(pickers) != 3 {
		t.Fatalf("picker count = %d, want 3", len(pickers))
	}
	if !pickers[0].Series || len(pickers[0].Events) != 2 {
		t.Fatalf("breakfast picker = %#v", pickers[0])
	}
	if pickers[2].Series || len(pickers[2].Events) != 1 {
		t.Fatalf("single event picker = %#v", pickers[2])
	}
}

func TestSeparateFamilySummaryUsesParts(t *testing.T) {
	event := store.Event{ID: 1, Name: "Breakfast", Date: "2026-07-10"}
	attendance := eventAttendance{
		Event:          event,
		FamilyChecked:  true,
		TogetherWeight: 2500000,
		PersonAttendance: []personAttendance{
			{Person: store.Person{ID: 1, Name: "Alice"}, Checked: true},
			{Person: store.Person{ID: 2, Name: "Bob"}, Checked: true},
		},
	}
	group := attendanceGroup{Events: []eventAttendance{attendance}}

	if got := summarizeAttendanceGroup(group); got != "Breakfast (2.5)" {
		t.Fatalf("summary = %q, want Breakfast (2.5)", got)
	}
}

func TestBuildEventSummaries(t *testing.T) {
	database, err := store.Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}

	defer database.Close()

	trip, err := database.CreateTrip("Summary", "2026-07-10", "2026-07-10", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	family, err := database.CreateFamily(trip.ID, "Dupont", "separate", 0)
	if err != nil {
		t.Fatal(err)
	}
	person, err := database.CreatePerson(trip.ID, family.ID, "Alice")
	if err != nil {
		t.Fatal(err)
	}
	event, err := database.CreateEvent(trip.ID, "Dinner", "2026-07-10", "meal")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetFamilyEventAttendance(
		trip.ID, family.ID, event.ID, 0, []int64{person.ID},
	); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreateBill(
		trip.ID,
		"Food",
		"2026-07-10",
		person.ID,
		1000,
		"total",
		0,
		"",
		[]int64{event.ID},
	); err != nil {
		t.Fatal(err)
	}

	application, err := New(database)
	if err != nil {
		t.Fatal(err)
	}
	summaries, err := application.buildEventSummaries(trip.ID, []store.Event{event})
	if err != nil {
		t.Fatal(err)
	}
	if len(summaries) != 1 {
		t.Fatalf("summary count = %d, want 1", len(summaries))
	}
	if summaries[0].AmountCents != 1000 ||
		summaries[0].PartsMicro != 1000000 ||
		summaries[0].PerPartCents != 1000 {
		t.Fatalf("summary = %#v", summaries[0])
	}
}

func TestBuildEventBillsShowsAllocatedAmount(t *testing.T) {
	database, err := store.Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	trip, err := database.CreateTrip("Event bills", "", "", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	family, err := database.CreateFamily(trip.ID, "Dupont", "separate", 0)
	if err != nil {
		t.Fatal(err)
	}
	person, err := database.CreatePerson(trip.ID, family.ID, "Alice")
	if err != nil {
		t.Fatal(err)
	}
	event1, err := database.CreateEvent(trip.ID, "Dinner", "2026-07-10", "meal")
	if err != nil {
		t.Fatal(err)
	}
	event2, err := database.CreateEvent(trip.ID, "Lunch", "2026-07-11", "meal")
	if err != nil {
		t.Fatal(err)
	}
	for _, eventID := range []int64{event1.ID, event2.ID} {
		if err := database.SetFamilyEventAttendance(
			trip.ID, family.ID, eventID, 0, []int64{person.ID},
		); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := database.CreateBill(
		trip.ID, "Groceries", "2026-07-10", person.ID,
		1000, "total", 0, "", []int64{event1.ID, event2.ID},
	); err != nil {
		t.Fatal(err)
	}

	application, err := New(database)
	if err != nil {
		t.Fatal(err)
	}
	views, err := application.buildEventBills(trip.ID, event1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 || views[0].AmountCents != 500 {
		t.Fatalf("event bills = %#v", views)
	}
	amount := int64(0)
	for _, view := range views {
		amount += view.AmountCents
	}
	if amount != 500 {
		t.Fatalf("headline amount from breakdown = %d, want 500", amount)
	}
}
