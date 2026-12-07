package warehouse

import (
	"errors"
	"time"
)

var (
	ErrInvalidSKU        = errors.New("sku is required")
	ErrInvalidBatchID    = errors.New("batch_id is required")
	ErrInvalidQuantity   = errors.New("quantity must be greater than zero")
	ErrInvalidWeight     = errors.New("weight_kg must be greater than zero")
	ErrInvalidDistance   = errors.New("distance_km must not be negative")
	ErrInvalidMinStock   = errors.New("min_stock must not be negative")
	ErrInsufficientStock = errors.New("insufficient usable stock")
	ErrStrategyRequired  = errors.New("picking and shipping strategy are required")
	ErrUnknownStrategy   = errors.New("unknown strategy")
)

type EventType string

const (
	EventStockIn       EventType = "STOCK_IN"
	EventStockOut      EventType = "STOCK_OUT"
	EventExpiryWarning EventType = "EXPIRY_WARNING"
)

type ItemBatch struct {
	BatchID   string    `json:"batch_id"`
	SKU       string    `json:"sku"`
	Quantity  int       `json:"quantity"`
	CreatedAt time.Time `json:"created_at"`
	ExpiredAt time.Time `json:"expired_at,omitempty"`
}

type PickedBatch struct {
	BatchID string `json:"batch_id"`
	Qty     int    `json:"qty"`
}

type StockOutParams struct {
	SKU        string  `json:"sku"`
	Quantity   int     `json:"quantity"`
	WeightKg   float64 `json:"weight_kg"`
	DistanceKm int     `json:"distance_km"`
	Picking    string  `json:"picking"`  // fifo | fefo | lifo, empty = default strategy
	Shipping   string  `json:"shipping"` // regular | express | cargo, empty = default strategy
}

type StockOutResult struct {
	SKU              string        `json:"sku"`
	PickedQty        int           `json:"picked_qty"`
	PickedFrom       []PickedBatch `json:"picked_from"`
	PickingStrategy  string        `json:"picking_strategy"`
	ShippingStrategy string        `json:"shipping_strategy"`
	ShippingCost     float64       `json:"shipping_cost"`
}

type StockEvent struct {
	Type             EventType `json:"type"`
	SKU              string    `json:"sku"`
	BatchID          string    `json:"batch_id"`
	DeltaQty         int       `json:"delta_qty"`
	RemainingQty     int       `json:"remaining_qty"`
	MinThreshold     int       `json:"min_threshold"`
	ShippingCost     float64   `json:"shipping_cost"`
	ExpiredAt        time.Time `json:"expired_at,omitempty"`
	OccurredAt       time.Time `json:"occurred_at"`
	PickingStrategy  string    `json:"picking_strategy"`
	ShippingStrategy string    `json:"shipping_strategy"`
}
