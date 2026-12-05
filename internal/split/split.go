package split

import (
	"sort"
)

type Share struct {
	ID     int64
	Weight int64
}

type Allocation struct {
	ID    int64
	Cents int64
}

type Balance struct {
	ID    int64
	Cents int64
}

type Settlement struct {
	FromID int64
	ToID   int64
	Cents  int64
}

func AllocateCents(total int64, shares []Share) []Allocation {
	if total <= 0 {
		result := make([]Allocation, 0, len(shares))
		for _, share := range shares {
			result = append(result, Allocation{ID: share.ID, Cents: 0})
		}
		return result
	}

	merged := make(map[int64]int64)
	for _, share := range shares {
		if share.Weight > 0 {
			merged[share.ID] += share.Weight
		}
	}

	type remainderShare struct {
		id        int64
		base      int64
		remainder int64
		weight    int64
	}

	totalWeight := int64(0)
	for _, weight := range merged {
		totalWeight += weight
	}
	if totalWeight == 0 {
		return nil
	}

	parts := make([]remainderShare, 0, len(merged))
	allocated := int64(0)
	for id, weight := range merged {
		numerator := total * weight
		base := numerator / totalWeight
		remainder := numerator % totalWeight
		allocated += base
		parts = append(parts, remainderShare{id: id, base: base, remainder: remainder, weight: weight})
	}

	sort.Slice(parts, func(i, j int) bool {
		if parts[i].remainder != parts[j].remainder {
			return parts[i].remainder > parts[j].remainder
		}
		if parts[i].weight != parts[j].weight {
			return parts[i].weight > parts[j].weight
		}
		return parts[i].id < parts[j].id
	})

	leftover := total - allocated
	for i := int64(0); i < leftover && i < int64(len(parts)); i++ {
		parts[i].base++
	}

	sort.Slice(parts, func(i, j int) bool {
		return parts[i].id < parts[j].id
	})

	result := make([]Allocation, 0, len(parts))
	for _, part := range parts {
		result = append(result, Allocation{ID: part.id, Cents: part.base})
	}
	return result
}

func ComputeSettlements(balances []Balance) []Settlement {
	type signedBalance struct {
		id    int64
		cents int64
	}

	creditors := make([]signedBalance, 0)
	debtors := make([]signedBalance, 0)
	for _, balance := range balances {
		if balance.Cents > 0 {
			creditors = append(creditors, signedBalance{id: balance.ID, cents: balance.Cents})
		} else if balance.Cents < 0 {
			debtors = append(debtors, signedBalance{id: balance.ID, cents: -balance.Cents})
		}
	}

	sort.Slice(creditors, func(i, j int) bool {
		if creditors[i].cents != creditors[j].cents {
			return creditors[i].cents > creditors[j].cents
		}
		return creditors[i].id < creditors[j].id
	})
	sort.Slice(debtors, func(i, j int) bool {
		if debtors[i].cents != debtors[j].cents {
			return debtors[i].cents > debtors[j].cents
		}
		return debtors[i].id < debtors[j].id
	})

	settlements := make([]Settlement, 0)
	creditIndex, debitIndex := 0, 0
	for creditIndex < len(creditors) && debitIndex < len(debtors) {
		creditor := &creditors[creditIndex]
		debtor := &debtors[debitIndex]
		amount := creditor.cents
		if debtor.cents < amount {
			amount = debtor.cents
		}
		if amount > 0 {
			settlements = append(settlements, Settlement{
				FromID: debtor.id,
				ToID:   creditor.id,
				Cents:  amount,
			})
		}
		creditor.cents -= amount
		debtor.cents -= amount
		if creditor.cents == 0 {
			creditIndex++
		}
		if debtor.cents == 0 {
			debitIndex++
		}
	}
	return settlements
}
