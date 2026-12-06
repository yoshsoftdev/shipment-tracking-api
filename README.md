# Shipment Tracking API

Take-home test backend: API pelacakan shipment (Bagian A), code review (`REVIEW.md`), laporan MIS (`mis/MIS.md`),
dan keputusan desain (`DECISIONS.md`).

**Video walkthrough:** https://drive.google.com/file/d/1439DkyEb8aI58z55fgsiYxc7PR7PZG-V/view?usp=sharing

**Stack:** Go 1.25, Fiber v2, PostgreSQL 16 (pgx v5).

## Cara menjalankan

Butuh Go 1.25+ dan Docker.

```bash
make db      # Postgres di localhost:5433, berisi database app, app_test, dan mis
make run     # API di http://localhost:8080 (tabel dibuat otomatis saat start)
make test    # unit + integration test (butuh `make db`)
make reset   # hapus semua data Postgres
```

Tanpa `make`: `docker compose up -d --wait db`, lalu `go run ./cmd/api`.
Konfigurasi lewat environment: `DATABASE_URL` (default `postgres://app:app@localhost:5433/app?sslmode=disable`) dan `PORT` (default `8080`).

Lima driver (id 1–5) dibuat otomatis, karena soal tidak menyediakan endpoint untuk driver.

## Endpoint

| Method | Path | Body | Sukses |
|---|---|---|---|
| POST | `/shipments` | `{"origin","destination","weight_kg"}`, header opsional `Idempotency-Key` | 201 |
| GET | `/shipments/{id}` | | 200, termasuk `history` |
| GET | `/shipments?status=&page=&limit=` | | 200, `limit` default 20, maks 100 |
| POST | `/shipments/{id}/status` | `{"status"}` | 200 |
| POST | `/shipments/{id}/assign` | `{"driver_id"}` | 200 |

Sukses: `{"data": ...}` (list juga punya `meta`). Gagal: `{"error": {"code", "message"}}`.

| HTTP | `code` | Kapan |
|---|---|---|
| 400 | `invalid_input` | Body/query/id tidak valid, field tidak dikenal, status tidak dikenal |
| 404 | `shipment_not_found` | Shipment tidak ada |
| 409 | `invalid_transition` | Status loncat, mundur, sama, atau batal setelah `in_transit` |
| 409 | `driver_required` | `picked_up` sebelum ada driver |
| 409 | `not_assignable` | Assign saat status bukan `created` |
| 409 | `driver_at_capacity` | Driver sudah memegang 5 shipment aktif |
| 422 | `driver_not_found` | `driver_id` tidak ada |
| 422 | `idempotency_key_reused` | `Idempotency-Key` sama dengan body berbeda |
| 500 | `internal_error` | Error tak terduga (detail hanya di log server) |

Request ulang dengan `Idempotency-Key` dan body yang sama mengembalikan shipment yang sama (201) dengan header
`Idempotent-Replayed: true`.

Contoh:

```bash
curl -X POST localhost:8080/shipments -H 'Content-Type: application/json' -H 'Idempotency-Key: order-123' \
  -d '{"origin":"Jakarta","destination":"Surabaya","weight_kg":12.5}'
curl -X POST localhost:8080/shipments/1/assign -H 'Content-Type: application/json' -d '{"driver_id":1}'
curl -X POST localhost:8080/shipments/1/status -H 'Content-Type: application/json' -d '{"status":"picked_up"}'
curl 'localhost:8080/shipments?status=picked_up&page=1&limit=10'
```

## Struktur kode

```
cmd/api/main.go                 wiring Fiber, graceful shutdown
internal/db/                    koneksi + migrasi SQL (migrations/0001_init.sql)
internal/shipment/model.go      status, CheckTransition (aturan 2-4), error domain
internal/shipment/service.go    validasi input, hash body untuk idempotency
internal/shipment/repository.go SQL: transaksi, row lock, idempotency key, kapasitas driver
internal/shipment/handler.go    HTTP handler + ErrorHandler (error -> HTTP status)
internal/shipment/*_test.go     tiga test (lihat DECISIONS.md bagian 5)
review/handler.go               kode untuk Bagian B
mis/                            schema, seed, dan jawaban Bagian C
```

Asumsi dan alasan desain ada di [DECISIONS.md](DECISIONS.md).
