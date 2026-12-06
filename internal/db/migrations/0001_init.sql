-- There is no endpoint to manage drivers, so a few are seeded here.
CREATE TABLE drivers (
    id   BIGSERIAL PRIMARY KEY,
    name TEXT NOT NULL
);
INSERT INTO drivers (name) VALUES ('Andi'), ('Budi'), ('Citra'), ('Dewi'), ('Eko');

CREATE TABLE shipments (
    id          BIGSERIAL PRIMARY KEY,
    origin      TEXT          NOT NULL,
    destination TEXT          NOT NULL,
    weight_kg   NUMERIC(10,2) NOT NULL CHECK (weight_kg > 0),
    driver_id   BIGINT REFERENCES drivers (id),
    status      TEXT          NOT NULL DEFAULT 'created'
        CHECK (status IN ('created', 'picked_up', 'in_transit', 'delivered', 'cancelled')),
    created_at  TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ   NOT NULL DEFAULT NOW()
);

-- Driver capacity check: counts one driver's active shipments only.
CREATE INDEX idx_shipments_driver_active ON shipments (driver_id)
    WHERE status IN ('created', 'picked_up', 'in_transit');

-- GET /shipments?status=...: filter by status, newest first.
CREATE INDEX idx_shipments_status_id ON shipments (status, id DESC);

CREATE TABLE shipment_status_history (
    id          BIGSERIAL PRIMARY KEY,
    shipment_id BIGINT      NOT NULL REFERENCES shipments (id),
    from_status TEXT,                 -- NULL for the entry written when the shipment is created
    to_status   TEXT        NOT NULL,
    changed_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_status_history_shipment ON shipment_status_history (shipment_id, id);

-- One row per Idempotency-Key used on POST /shipments.
-- shipment_id is filled in the same transaction that claims the key, so other requests never see it NULL.
CREATE TABLE idempotency_keys (
    key          TEXT PRIMARY KEY,
    request_hash TEXT        NOT NULL,
    shipment_id  BIGINT REFERENCES shipments (id),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
