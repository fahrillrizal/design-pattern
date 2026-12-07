package warehouse

import (
	"slices"
	"time"
)

// PickingStrategy decides which batches stock is taken from.
type PickingStrategy interface {
	Name() string
	PlanPick(batches []ItemBatch, qty int, now time.Time) ([]PickedBatch, error)
}

// ShippingStrategy calculates the shipping cost of an outgoing order.
type ShippingStrategy interface {
	Name() string
	CalculateCost(weightKg float64, distanceKm int) (float64, error)
}

type FIFOStrategy struct{}

func (FIFOStrategy) Name() string { return "fifo" }

func (FIFOStrategy) PlanPick(batches []ItemBatch, qty int, now time.Time) ([]PickedBatch, error) {
	sorted := slices.Clone(batches)
	slices.SortFunc(sorted, func(a, b ItemBatch) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return planPick(sorted, qty, now)
}

type FEFOStrategy struct{}

func (FEFOStrategy) Name() string { return "fefo" }

func (FEFOStrategy) PlanPick(batches []ItemBatch, qty int, now time.Time) ([]PickedBatch, error) {
	sorted := slices.Clone(batches)
	slices.SortFunc(sorted, func(a, b ItemBatch) int {
		if a.ExpiredAt.IsZero() != b.ExpiredAt.IsZero() {
			if a.ExpiredAt.IsZero() {
				return 1
			}
			return -1
		}
		if c := a.ExpiredAt.Compare(b.ExpiredAt); c != 0 {
			return c
		}
		return a.CreatedAt.Compare(b.CreatedAt)
	})
	return planPick(sorted, qty, now)
}

type LIFOStrategy struct{}

func (LIFOStrategy) Name() string { return "lifo" }

func (LIFOStrategy) PlanPick(batches []ItemBatch, qty int, now time.Time) ([]PickedBatch, error) {
	sorted := slices.Clone(batches)
	slices.SortFunc(sorted, func(a, b ItemBatch) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return planPick(sorted, qty, now)
}

func planPick(sorted []ItemBatch, qty int, now time.Time) ([]PickedBatch, error) {
	if qty <= 0 {
		return nil, ErrInvalidQuantity
	}
	var picks []PickedBatch
	need := qty
	for _, b := range sorted {
		if need == 0 {
			break
		}
		if b.Quantity <= 0 || (!b.ExpiredAt.IsZero() && !b.ExpiredAt.After(now)) {
			continue
		}
		take := min(need, b.Quantity)
		picks = append(picks, PickedBatch{BatchID: b.BatchID, Qty: take})
		need -= take
	}
	if need > 0 {
		return nil, ErrInsufficientStock
	}
	return picks, nil
}

type RegularShipping struct{}

func (RegularShipping) Name() string { return "regular" }

func (RegularShipping) CalculateCost(weightKg float64, distanceKm int) (float64, error) {
	if weightKg <= 0 {
		return 0, ErrInvalidWeight
	}
	if distanceKm < 0 {
		return 0, ErrInvalidDistance
	}
	return 10_000 + weightKg*2_000 + float64(distanceKm)*500, nil
}

type ExpressShipping struct{}

func (ExpressShipping) Name() string { return "express" }

func (ExpressShipping) CalculateCost(weightKg float64, distanceKm int) (float64, error) {
	if weightKg <= 0 {
		return 0, ErrInvalidWeight
	}
	if distanceKm < 0 {
		return 0, ErrInvalidDistance
	}
	return 25_000 + weightKg*4_000 + float64(distanceKm)*1_000, nil
}

type CargoShipping struct{}

func (CargoShipping) Name() string { return "cargo" }

func (CargoShipping) CalculateCost(weightKg float64, distanceKm int) (float64, error) {
	if weightKg <= 0 {
		return 0, ErrInvalidWeight
	}
	if distanceKm < 0 {
		return 0, ErrInvalidDistance
	}
	chargeable := max(weightKg, 10) // minimum chargeable weight
	return chargeable*1_200 + float64(distanceKm)*300, nil
}
