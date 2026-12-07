package warehouse

import (
	"context"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Warehouse is the Subject: it owns stock and notifies observers.
type Warehouse struct {
	pool      *pgxpool.Pool
	now       func() time.Time
	mu        sync.RWMutex
	observers []StockObserver
	picking   PickingStrategy
	shipping  ShippingStrategy
}

func NewWarehouse(pool *pgxpool.Pool, picking PickingStrategy, shipping ShippingStrategy) (*Warehouse, error) {
	if picking == nil || shipping == nil {
		return nil, ErrStrategyRequired
	}
	return &Warehouse{pool: pool, now: time.Now, picking: picking, shipping: shipping}, nil
}

func (w *Warehouse) SetPickingStrategy(s PickingStrategy) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.picking = s
}

func (w *Warehouse) SetShippingStrategy(s ShippingStrategy) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.shipping = s
}

func (w *Warehouse) Attach(o StockObserver) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.observers = append(w.observers, o)
}

func (w *Warehouse) Detach(o StockObserver) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for i, obs := range w.observers {
		if obs == o {
			w.observers = append(w.observers[:i], w.observers[i+1:]...)
			return
		}
	}
}

// notify copies observers before releasing the lock, so an observer may read the Warehouse freely.
func (w *Warehouse) notify(event StockEvent) {
	w.mu.RLock()
	observers := append([]StockObserver(nil), w.observers...)
	w.mu.RUnlock()
	for _, o := range observers {
		o.OnStockEvent(event)
	}
}

func (w *Warehouse) SetMinStock(ctx context.Context, sku string, minStock int) error {
	if sku == "" {
		return ErrInvalidSKU
	}
	if minStock < 0 {
		return ErrInvalidMinStock
	}
	_, err := w.pool.Exec(ctx, `
		INSERT INTO sku_settings (sku, min_stock) VALUES ($1, $2)
		ON CONFLICT (sku) DO UPDATE SET min_stock = EXCLUDED.min_stock, updated_at = NOW()`,
		sku, minStock)
	return err
}

// StockIn stores a new batch and notifies observers after the insert.
func (w *Warehouse) StockIn(ctx context.Context, batch ItemBatch) (int, error) {
	if batch.SKU == "" {
		return 0, ErrInvalidSKU
	}
	if batch.BatchID == "" {
		return 0, ErrInvalidBatchID
	}
	if batch.Quantity <= 0 {
		return 0, ErrInvalidQuantity
	}
	if batch.CreatedAt.IsZero() {
		batch.CreatedAt = w.now()
	}
	var expired *time.Time
	if !batch.ExpiredAt.IsZero() {
		expired = &batch.ExpiredAt
	}

	if _, err := w.pool.Exec(ctx, `
		INSERT INTO item_batches (batch_id, sku, quantity, created_at, expired_at)
		VALUES ($1, $2, $3, $4, $5)`,
		batch.BatchID, batch.SKU, batch.Quantity, batch.CreatedAt, expired); err != nil {
		return 0, err
	}

	remaining, err := w.totalStock(ctx, batch.SKU)
	if err != nil {
		return 0, err
	}
	w.notify(StockEvent{
		Type:         EventStockIn,
		SKU:          batch.SKU,
		BatchID:      batch.BatchID,
		DeltaQty:     batch.Quantity,
		RemainingQty: remaining,
		MinThreshold: w.minStock(ctx, batch.SKU),
		ExpiredAt:    batch.ExpiredAt,
		OccurredAt:   w.now(),
	})
	return remaining, nil
}

func (w *Warehouse) totalStock(ctx context.Context, sku string) (int, error) {
	var total int
	err := w.pool.QueryRow(ctx,
		`SELECT COALESCE(SUM(quantity), 0) FROM item_batches WHERE sku = $1`, sku).Scan(&total)
	return total, err
}

func (w *Warehouse) minStock(ctx context.Context, sku string) int {
	var minStock int
	if err := w.pool.QueryRow(ctx,
		`SELECT min_stock FROM sku_settings WHERE sku = $1`, sku).Scan(&minStock); err != nil {
		return 0
	}
	return minStock
}

// StockOut picks stock with the requested strategy and notifies only after commit.
func (w *Warehouse) StockOut(ctx context.Context, p StockOutParams) (StockOutResult, error) {
	if p.SKU == "" {
		return StockOutResult{}, ErrInvalidSKU
	}
	if p.Quantity <= 0 {
		return StockOutResult{}, ErrInvalidQuantity
	}

	w.mu.RLock()
	picking, shipping := w.picking, w.shipping
	w.mu.RUnlock()
	if p.Picking != "" {
		s, err := resolvePicking(p.Picking)
		if err != nil {
			return StockOutResult{}, err
		}
		picking = s
	}
	if p.Shipping != "" {
		s, err := resolveShipping(p.Shipping)
		if err != nil {
			return StockOutResult{}, err
		}
		shipping = s
	}

	// Fail fast on shipping input before touching stock.
	cost, err := shipping.CalculateCost(p.WeightKg, p.DistanceKm)
	if err != nil {
		return StockOutResult{}, err
	}

	now := w.now()
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return StockOutResult{}, err
	}
	defer tx.Rollback(ctx) // no-op after Commit

	batches, err := lockBatches(ctx, tx, p.SKU)
	if err != nil {
		return StockOutResult{}, err
	}

	picks, err := picking.PlanPick(batches, p.Quantity, now)
	if err != nil {
		return StockOutResult{}, err
	}

	remaining := 0
	for _, b := range batches {
		remaining += b.Quantity
	}
	for _, pick := range picks {
		if _, err := tx.Exec(ctx,
			`UPDATE item_batches SET quantity = quantity - $1 WHERE batch_id = $2`,
			pick.Qty, pick.BatchID); err != nil {
			return StockOutResult{}, err
		}
		remaining -= pick.Qty
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO stock_events (event_type, sku, batch_id, delta_qty, remaining_qty, picking_strategy, shipping_strategy, shipping_cost)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		EventStockOut, p.SKU, "", p.Quantity, remaining,
		picking.Name(), shipping.Name(), cost); err != nil {
		return StockOutResult{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return StockOutResult{}, err
	}

	w.notify(StockEvent{
		Type:             EventStockOut,
		SKU:              p.SKU,
		DeltaQty:         p.Quantity,
		RemainingQty:     remaining,
		MinThreshold:     w.minStock(ctx, p.SKU),
		ShippingCost:     cost,
		OccurredAt:       now,
		PickingStrategy:  picking.Name(),
		ShippingStrategy: shipping.Name(),
	})

	return StockOutResult{
		SKU:              p.SKU,
		PickedQty:        p.Quantity,
		PickedFrom:       picks,
		PickingStrategy:  picking.Name(),
		ShippingStrategy: shipping.Name(),
		ShippingCost:     cost,
	}, nil
}

// ScanExpiring notifies observers for batches expiring within the window.
func (w *Warehouse) ScanExpiring(ctx context.Context, within time.Duration) (int, error) {
	now := w.now()
	batches, err := w.expiringBatches(ctx, now.Add(within))
	if err != nil {
		return 0, err
	}
	for _, b := range batches {
		w.notify(StockEvent{
			Type:       EventExpiryWarning,
			SKU:        b.SKU,
			BatchID:    b.BatchID,
			ExpiredAt:  b.ExpiredAt,
			OccurredAt: now,
		})
	}
	return len(batches), nil
}

func resolvePicking(name string) (PickingStrategy, error) {
	switch name {
	case "fifo":
		return FIFOStrategy{}, nil
	case "fefo":
		return FEFOStrategy{}, nil
	case "lifo":
		return LIFOStrategy{}, nil
	}
	return nil, ErrUnknownStrategy
}

func resolveShipping(name string) (ShippingStrategy, error) {
	switch name {
	case "regular":
		return RegularShipping{}, nil
	case "express":
		return ExpressShipping{}, nil
	case "cargo":
		return CargoShipping{}, nil
	}
	return nil, ErrUnknownStrategy
}
