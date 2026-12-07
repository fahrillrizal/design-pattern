CREATE TABLE IF NOT EXISTS sku_settings (
    sku         TEXT PRIMARY KEY,
    min_stock   INT NOT NULL DEFAULT 0 CHECK (min_stock >= 0),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS item_batches (
    batch_id    TEXT PRIMARY KEY,
    sku         TEXT NOT NULL,
    quantity    INT NOT NULL CHECK (quantity >= 0),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expired_at  TIMESTAMPTZ NULL
);

CREATE INDEX IF NOT EXISTS idx_item_batches_sku_created
    ON item_batches (sku, created_at ASC)
    WHERE quantity > 0;

CREATE INDEX IF NOT EXISTS idx_item_batches_sku_expired
    ON item_batches (sku, expired_at ASC NULLS LAST)
    WHERE quantity > 0;

CREATE TABLE IF NOT EXISTS stock_events (
    id                BIGSERIAL PRIMARY KEY,
    event_type        TEXT NOT NULL,
    sku               TEXT NOT NULL,
    batch_id          TEXT NOT NULL DEFAULT '',
    delta_qty         INT NOT NULL,
    remaining_qty     INT NOT NULL,
    picking_strategy  TEXT NOT NULL DEFAULT '',
    shipping_strategy TEXT NOT NULL DEFAULT '',
    shipping_cost     NUMERIC(12, 2) NOT NULL DEFAULT 0,
    occurred_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_stock_events_sku_time
    ON stock_events (sku, occurred_at DESC);
