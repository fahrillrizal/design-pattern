package warehouse

import (
	"fmt"
	"sync"
	"time"
)

// StockObserver is notified after a stock mutation is committed.
type StockObserver interface {
	OnStockEvent(event StockEvent)
}

// LowStockNotifier alerts when remaining stock drops to the SKU threshold.
type LowStockNotifier struct {
	mu     sync.Mutex
	alerts []string
	sink   func(string)
}

func NewLowStockNotifier(sink func(string)) *LowStockNotifier {
	return &LowStockNotifier{sink: sink}
}

func (n *LowStockNotifier) OnStockEvent(event StockEvent) {
	if event.Type != EventStockOut || event.RemainingQty > event.MinThreshold {
		return
	}
	msg := fmt.Sprintf("low stock: sku=%s remaining=%d threshold=%d", event.SKU, event.RemainingQty, event.MinThreshold)
	n.mu.Lock()
	n.alerts = append(n.alerts, msg)
	n.mu.Unlock()
	if n.sink != nil {
		n.sink(msg)
	}
}

func (n *LowStockNotifier) Alerts() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.alerts...)
}

// ExpiryWatcher alerts on batches expiring within WarnBefore.
type ExpiryWatcher struct {
	WarnBefore time.Duration

	mu       sync.Mutex
	warnings []string
	sink     func(string)
}

func NewExpiryWatcher(warnBefore time.Duration, sink func(string)) *ExpiryWatcher {
	return &ExpiryWatcher{WarnBefore: warnBefore, sink: sink}
}

func (w *ExpiryWatcher) OnStockEvent(event StockEvent) {
	if event.ExpiredAt.IsZero() || event.ExpiredAt.Sub(event.OccurredAt) > w.WarnBefore {
		return
	}
	msg := fmt.Sprintf("expiring soon: sku=%s batch=%s expired_at=%s",
		event.SKU, event.BatchID, event.ExpiredAt.Format(time.DateOnly))
	w.mu.Lock()
	w.warnings = append(w.warnings, msg)
	w.mu.Unlock()
	if w.sink != nil {
		w.sink(msg)
	}
}

func (w *ExpiryWatcher) Warnings() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.warnings...)
}

// MetricsSnapshot is a copy of the dashboard state, safe to share.
type MetricsSnapshot struct {
	TotalIn           int            `json:"total_in"`
	TotalOut          int            `json:"total_out"`
	TotalShippingCost float64        `json:"total_shipping_cost"`
	LowStockEvents    int            `json:"low_stock_events"`
	ExpiryWarnings    int            `json:"expiry_warnings"`
	StockPerSKU       map[string]int `json:"stock_per_sku"`
}

// MetricsObserver keeps dashboard counters from stock events.
type MetricsObserver struct {
	mu   sync.Mutex
	snap MetricsSnapshot
}

func NewMetricsObserver() *MetricsObserver {
	return &MetricsObserver{snap: MetricsSnapshot{StockPerSKU: map[string]int{}}}
}

func (m *MetricsObserver) OnStockEvent(event StockEvent) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch event.Type {
	case EventStockIn:
		m.snap.TotalIn += event.DeltaQty
	case EventStockOut:
		m.snap.TotalOut += event.DeltaQty
		m.snap.TotalShippingCost += event.ShippingCost
		if event.RemainingQty <= event.MinThreshold {
			m.snap.LowStockEvents++
		}
	case EventExpiryWarning:
		m.snap.ExpiryWarnings++
	}
	m.snap.StockPerSKU[event.SKU] = event.RemainingQty
}

// Snapshot returns a copy so callers never share the internal map.
func (m *MetricsObserver) Snapshot() MetricsSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	snap := m.snap
	snap.StockPerSKU = make(map[string]int, len(m.snap.StockPerSKU))
	for k, v := range m.snap.StockPerSKU {
		snap.StockPerSKU[k] = v
	}
	return snap
}
