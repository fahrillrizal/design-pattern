package warehouse

import (
	"testing"
	"time"
)

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	ts, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatalf("parse time %q: %v", s, err)
	}
	return ts
}

func TestPlanPick(t *testing.T) {
	now := mustTime(t, "2026-12-07T00:00:00Z")
	batches := []ItemBatch{
		{BatchID: "late", Quantity: 5, CreatedAt: mustTime(t, "2026-12-05T00:00:00Z"), ExpiredAt: mustTime(t, "2027-06-01T00:00:00Z")},
		{BatchID: "early", Quantity: 3, CreatedAt: mustTime(t, "2026-12-01T00:00:00Z"), ExpiredAt: mustTime(t, "2027-03-01T00:00:00Z")},
		{BatchID: "expired", Quantity: 99, CreatedAt: mustTime(t, "2026-11-01T00:00:00Z"), ExpiredAt: mustTime(t, "2026-12-01T00:00:00Z")},
	}

	tests := []struct {
		name string
		s    PickingStrategy
		want []PickedBatch
	}{
		{"fifo takes oldest batch", FIFOStrategy{}, []PickedBatch{{"early", 3}, {"late", 2}}},
		{"fefo takes nearest expiry", FEFOStrategy{}, []PickedBatch{{"early", 3}, {"late", 2}}},
		{"lifo takes newest batch", LIFOStrategy{}, []PickedBatch{{"late", 5}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.s.PlanPick(batches, 5, now)
			if err != nil {
				t.Fatalf("PlanPick: %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("picks = %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("picks = %v, want %v", got, tt.want)
				}
			}
		})
	}

	fifo := FIFOStrategy{}
	if _, err := fifo.PlanPick(batches, 9, now); err != ErrInsufficientStock {
		t.Fatalf("want ErrInsufficientStock (expired batch is not usable), got %v", err)
	}
}

func TestFEFOPrefersSoonestExpiry(t *testing.T) {
	now := mustTime(t, "2026-12-07T00:00:00Z")
	batches := []ItemBatch{
		{BatchID: "old-but-late", Quantity: 10, CreatedAt: mustTime(t, "2026-01-01T00:00:00Z"), ExpiredAt: mustTime(t, "2027-12-01T00:00:00Z")},
		{BatchID: "new-but-soon", Quantity: 4, CreatedAt: mustTime(t, "2026-12-01T00:00:00Z"), ExpiredAt: mustTime(t, "2027-01-01T00:00:00Z")},
		{BatchID: "no-expiry", Quantity: 10, CreatedAt: mustTime(t, "2025-01-01T00:00:00Z")},
	}
	got, err := FEFOStrategy{}.PlanPick(batches, 4, now)
	if err != nil {
		t.Fatalf("PlanPick: %v", err)
	}
	if len(got) != 1 || got[0].BatchID != "new-but-soon" {
		t.Fatalf("fefo picks = %v, want new-but-soon first", got)
	}
}

func TestCalculateCost(t *testing.T) {
	tests := []struct {
		name    string
		s       ShippingStrategy
		weight  float64
		dist    int
		want    float64
		wantErr error
	}{
		{"regular", RegularShipping{}, 2, 10, 10000 + 4000 + 5000, nil},
		{"express", ExpressShipping{}, 2, 10, 25000 + 8000 + 10000, nil},
		{"cargo minimum weight", CargoShipping{}, 2, 10, 12000 + 3000, nil},
		{"cargo above minimum", CargoShipping{}, 20, 0, 24000, nil},
		{"zero weight rejected", RegularShipping{}, 0, 10, 0, ErrInvalidWeight},
		{"negative distance rejected", ExpressShipping{}, 1, -1, 0, ErrInvalidDistance},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.s.CalculateCost(tt.weight, tt.dist)
			if err != tt.wantErr {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err == nil && got != tt.want {
				t.Fatalf("cost = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLowStockNotifier(t *testing.T) {
	n := NewLowStockNotifier(nil)
	n.OnStockEvent(StockEvent{Type: EventStockOut, SKU: "A", RemainingQty: 11, MinThreshold: 10})
	if len(n.Alerts()) != 0 {
		t.Fatalf("no alert expected above threshold, got %v", n.Alerts())
	}
	n.OnStockEvent(StockEvent{Type: EventStockOut, SKU: "A", RemainingQty: 10, MinThreshold: 10})
	n.OnStockEvent(StockEvent{Type: EventStockIn, SKU: "A", RemainingQty: 1, MinThreshold: 10})
	if got := len(n.Alerts()); got != 1 {
		t.Fatalf("alerts = %d, want 1 (only stock-out)", got)
	}
}

func TestExpiryWatcher(t *testing.T) {
	now := mustTime(t, "2026-12-07T00:00:00Z")
	w := NewExpiryWatcher(7*24*time.Hour, nil)
	w.OnStockEvent(StockEvent{Type: EventExpiryWarning, SKU: "A", BatchID: "b1", ExpiredAt: now.Add(48 * time.Hour), OccurredAt: now})
	w.OnStockEvent(StockEvent{Type: EventExpiryWarning, SKU: "A", BatchID: "b2", ExpiredAt: now.Add(30 * 24 * time.Hour), OccurredAt: now})
	if got := len(w.Warnings()); got != 1 {
		t.Fatalf("warnings = %d, want 1", got)
	}
}

func TestMetricsObserver(t *testing.T) {
	now := mustTime(t, "2026-12-07T00:00:00Z")
	low := NewLowStockNotifier(nil)
	expiry := NewExpiryWatcher(24*time.Hour, nil)
	m := NewMetricsObserver()
	wh, err := NewWarehouse(nil, FIFOStrategy{}, RegularShipping{})
	if err != nil {
		t.Fatal(err)
	}
	wh.Attach(m)
	wh.Attach(low)
	wh.Attach(expiry)
	wh.notify(StockEvent{Type: EventStockIn, SKU: "A", DeltaQty: 50, RemainingQty: 50})
	wh.notify(StockEvent{Type: EventStockOut, SKU: "A", DeltaQty: 45, RemainingQty: 5, MinThreshold: 10, ShippingCost: 20_000})
	wh.notify(StockEvent{Type: EventExpiryWarning, SKU: "A", RemainingQty: 5, ExpiredAt: now.Add(time.Hour), OccurredAt: now})

	snap := m.Snapshot()
	if snap.TotalIn != 50 || snap.TotalOut != 45 || snap.TotalShippingCost != 20_000 {
		t.Fatalf("snapshot = %+v", snap)
	}
	if snap.StockPerSKU["A"] != 5 {
		t.Fatalf("stock per sku = %v, want A=5", snap.StockPerSKU)
	}
	if snap.ExpiryWarnings != 1 {
		t.Fatalf("expiry warnings = %d, want 1", snap.ExpiryWarnings)
	}

	// Snapshot must not expose the internal map.
	snap.StockPerSKU["A"] = 999
	if again := m.Snapshot(); again.StockPerSKU["A"] != 5 {
		t.Fatalf("snapshot leaked internal map: %v", again.StockPerSKU)
	}
}

type recordingObserver struct{ events []StockEvent }

func (r *recordingObserver) OnStockEvent(e StockEvent) { r.events = append(r.events, e) }

func TestAttachDetachNotify(t *testing.T) {
	wh, err := NewWarehouse(nil, FIFOStrategy{}, RegularShipping{})
	if err != nil {
		t.Fatal(err)
	}
	first := &recordingObserver{}
	second := &recordingObserver{}
	wh.Attach(first)
	wh.Attach(second)

	wh.notify(StockEvent{Type: EventStockIn, SKU: "A"})
	wh.Detach(first)
	wh.notify(StockEvent{Type: EventStockOut, SKU: "A"})

	if len(first.events) != 1 {
		t.Fatalf("detached observer got %d events, want 1", len(first.events))
	}
	if len(second.events) != 2 {
		t.Fatalf("attached observer got %d events, want 2", len(second.events))
	}
}
