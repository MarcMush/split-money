package split

import (
	"testing"
)

func TestAllocateCentsUsesLargestRemainder(t *testing.T) {
	allocations := AllocateCents(100, []Share{{ID: 1, Weight: 1}, {ID: 2, Weight: 1}, {ID: 3, Weight: 1}})
	total := int64(0)
	for _, allocation := range allocations {
		total += allocation.Cents
	}
	if total != 100 {
		t.Fatalf("allocated total = %d, want 100", total)
	}

	allocations = AllocateCents(1, []Share{{ID: 1, Weight: 1}, {ID: 2, Weight: 1}})
	if len(allocations) != 2 {
		t.Fatalf("allocation count = %d, want 2", len(allocations))
	}
	oneCentRecipients := 0
	for _, allocation := range allocations {
		if allocation.Cents == 1 {
			oneCentRecipients++
		}
	}
	if oneCentRecipients != 1 {
		t.Fatalf("one-cent recipients = %d, want 1", oneCentRecipients)
	}
}

func TestAllocateCentsMergesDuplicateIDs(t *testing.T) {
	allocations := AllocateCents(100, []Share{{ID: 1, Weight: 1}, {ID: 1, Weight: 2}, {ID: 2, Weight: 1}})
	got := map[int64]int64{}
	for _, allocation := range allocations {
		got[allocation.ID] = allocation.Cents
	}
	if got[1] != 75 || got[2] != 25 {
		t.Fatalf("allocations = %v, want {1:75 2:25}", got)
	}
}

func TestComputeSettlements(t *testing.T) {
	settlements := ComputeSettlements([]Balance{{ID: 1, Cents: 50}, {ID: 2, Cents: -30}, {ID: 3, Cents: -20}})
	if len(settlements) != 2 {
		t.Fatalf("settlement count = %d, want 2", len(settlements))
	}
	total := int64(0)
	for _, settlement := range settlements {
		total += settlement.Cents
	}
	if total != 50 {
		t.Fatalf("settled total = %d, want 50", total)
	}
}
