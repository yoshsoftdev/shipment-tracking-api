-- Skema untuk Bagian E (PostgreSQL). Semua timestamp disimpan dalam UTC (timestamptz).
CREATE TABLE drivers (
    id   BIGINT PRIMARY KEY,
    name TEXT NOT NULL
);

CREATE TABLE shipments (
    id           BIGINT PRIMARY KEY,
    origin       TEXT NOT NULL,
    destination  TEXT NOT NULL,
    weight_kg    NUMERIC(10,2) NOT NULL,
    driver_id    BIGINT REFERENCES drivers(id),
    status       TEXT NOT NULL,            -- created|picked_up|in_transit|delivered|cancelled
    created_at   TIMESTAMPTZ NOT NULL,
    promised_at  TIMESTAMPTZ NOT NULL,     -- janji tiba
    delivered_at TIMESTAMPTZ               -- NULL jika belum delivered
);
