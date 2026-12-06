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
