-- Seed idempotent: aman dijalankan berulang.
INSERT INTO sku_settings (sku, min_stock) VALUES
  ('SKU-001', 10),
  ('SKU-002', 20)
ON CONFLICT (sku) DO UPDATE SET min_stock = EXCLUDED.min_stock, updated_at = NOW();

INSERT INTO item_batches (batch_id, sku, quantity, created_at, expired_at) VALUES
  ('BATCH-001', 'SKU-001', 30, '2026-11-01T08:00:00Z', NULL),
  ('BATCH-002', 'SKU-001', 20, '2026-12-01T08:00:00Z', NULL),
  ('BATCH-003', 'SKU-001', 15, '2026-12-05T08:00:00Z', NULL),
  ('BATCH-004', 'SKU-002', 40, '2026-11-10T08:00:00Z', '2027-01-05T00:00:00Z'),
  ('BATCH-005', 'SKU-002', 25, '2026-11-20T08:00:00Z', '2026-12-12T00:00:00Z'),
  ('BATCH-006', 'SKU-002', 10, '2026-10-01T08:00:00Z', '2026-11-30T00:00:00Z')
ON CONFLICT (batch_id) DO UPDATE
  SET sku = EXCLUDED.sku, quantity = EXCLUDED.quantity,
      created_at = EXCLUDED.created_at, expired_at = EXCLUDED.expired_at;

-- id eksplisit + ON CONFLICT agar rerun tidak menggandakan histori
INSERT INTO stock_events (id, event_type, sku, batch_id, delta_qty, remaining_qty, picking_strategy, shipping_strategy, shipping_cost, occurred_at) VALUES
  (1, 'STOCK_IN',  'SKU-001', 'BATCH-001', 30, 30, '',     '',        0,     '2026-11-01T08:00:00Z'),
  (2, 'STOCK_IN',  'SKU-002', 'BATCH-004', 40, 40, '',     '',        0,     '2026-11-10T08:00:00Z'),
  (3, 'STOCK_IN',  'SKU-002', 'BATCH-005', 25, 65, '',     '',        0,     '2026-11-20T08:00:00Z'),
  (4, 'STOCK_IN',  'SKU-001', 'BATCH-002', 20, 50, '',     '',        0,     '2026-12-01T08:00:00Z'),
  (5, 'STOCK_IN',  'SKU-001', 'BATCH-003', 15, 65, '',     '',        0,     '2026-12-05T08:00:00Z'),
  (6, 'STOCK_OUT', 'SKU-001', '',          10, 55, 'fifo', 'regular', 21000, '2026-12-06T10:00:00Z'),
  (7, 'STOCK_OUT', 'SKU-002', '',          15, 50, 'fefo', 'express', 45000, '2026-12-06T14:00:00Z')
ON CONFLICT (id) DO NOTHING;

SELECT setval(pg_get_serial_sequence('stock_events', 'id'), COALESCE(MAX(id), 1)) FROM stock_events;
