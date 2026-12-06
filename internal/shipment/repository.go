package shipment

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const columns = `id, origin, destination, weight_kg, driver_id, status, created_at, updated_at`

// querier is satisfied by both *pgxpool.Pool and pgx.Tx.
type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

type Repository struct {
	db *pgxpool.Pool
}

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

func scanShipment(row pgx.Row) (Shipment, error) {
	var s Shipment
	err := row.Scan(&s.ID, &s.Origin, &s.Destination, &s.WeightKg, &s.DriverID, &s.Status, &s.CreatedAt, &s.UpdatedAt)
	return s, err
}

func addHistory(ctx context.Context, tx pgx.Tx, shipmentID int64, from *Status, to Status) error {
	_, err := tx.Exec(ctx,
		`INSERT INTO shipment_status_history (shipment_id, from_status, to_status) VALUES ($1, $2, $3)`,
		shipmentID, from, to)
	return err
}

// Create inserts a shipment and its first history entry in one transaction.
//
// With an Idempotency-Key the key is claimed first. If another request already holds the key,
// the INSERT ... ON CONFLICT waits until that transaction commits, then sees the key as taken and
// returns the shipment it created (replayed = true). A different body hash with the same key is rejected.
func (r *Repository) Create(ctx context.Context, in CreateInput, key, hash string) (out Shipment, replayed bool, err error) {
	err = pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if key != "" {
			tag, err := tx.Exec(ctx,
				`INSERT INTO idempotency_keys (key, request_hash) VALUES ($1, $2) ON CONFLICT (key) DO NOTHING`, key, hash)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				var storedHash string
				var id int64
				if err := tx.QueryRow(ctx,
					`SELECT request_hash, shipment_id FROM idempotency_keys WHERE key = $1`, key).Scan(&storedHash, &id); err != nil {
					return err
				}
				if storedHash != hash {
					return ErrIdempotencyMismatch
				}
				replayed = true
				out, err = getShipment(ctx, tx, id)
				return err
			}
		}

		var err error
		out, err = scanShipment(tx.QueryRow(ctx,
			`INSERT INTO shipments (origin, destination, weight_kg) VALUES ($1, $2, $3) RETURNING `+columns,
			in.Origin, in.Destination, in.WeightKg))
		if err != nil {
			return err
		}
		if err := addHistory(ctx, tx, out.ID, nil, StatusCreated); err != nil {
			return err
		}
		if key != "" {
			_, err = tx.Exec(ctx, `UPDATE idempotency_keys SET shipment_id = $2 WHERE key = $1`, key, out.ID)
		}
		return err
	})
	return out, replayed, err
}

func (r *Repository) Get(ctx context.Context, id int64) (Shipment, error) {
	return getShipment(ctx, r.db, id)
}

func getShipment(ctx context.Context, q querier, id int64) (Shipment, error) {
	s, err := scanShipment(q.QueryRow(ctx, `SELECT `+columns+` FROM shipments WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return s, ErrNotFound
	}
	if err != nil {
		return s, err
	}
	rows, err := q.Query(ctx,
		`SELECT from_status, to_status, changed_at FROM shipment_status_history WHERE shipment_id = $1 ORDER BY id`, id)
	if err != nil {
		return s, err
	}
	s.History, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (HistoryEntry, error) {
		var h HistoryEntry
		err := row.Scan(&h.FromStatus, &h.ToStatus, &h.ChangedAt)
		return h, err
	})
	return s, err
}

// List returns one page, newest first, and the total for the same filter.
func (r *Repository) List(ctx context.Context, f ListFilter) ([]Shipment, int, error) {
	where, args := "", []any{}
	if f.Status != "" {
		where, args = " WHERE status = $1", append(args, f.Status)
	}

	var total int
	if err := r.db.QueryRow(ctx, `SELECT COUNT(*) FROM shipments`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	args = append(args, f.Limit, (f.Page-1)*f.Limit)
	rows, err := r.db.Query(ctx, fmt.Sprintf(`SELECT %s FROM shipments%s ORDER BY id DESC LIMIT $%d OFFSET $%d`,
		columns, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Shipment, error) { return scanShipment(row) })
	return list, total, err
}

// UpdateStatus locks the shipment row, so two concurrent changes to one shipment run one after the other
// and the second one is checked against the status the first one wrote.
func (r *Repository) UpdateStatus(ctx context.Context, id int64, to Status) (Shipment, error) {
	var out Shipment
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		var from Status
		var driverID *int64
		err := tx.QueryRow(ctx, `SELECT status, driver_id FROM shipments WHERE id = $1 FOR UPDATE`, id).Scan(&from, &driverID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := CheckTransition(from, to, driverID != nil); err != nil {
			return err
		}
		out, err = scanShipment(tx.QueryRow(ctx,
			`UPDATE shipments SET status = $2, updated_at = NOW() WHERE id = $1 RETURNING `+columns, id, to))
		if err != nil {
			return err
		}
		return addHistory(ctx, tx, id, &from, to)
	})
	return out, err
}

// Assign gives a shipment to a driver without letting the driver exceed MaxActivePerDriver.
//
// The driver row is locked first (SELECT ... FOR UPDATE). Every assign to the same driver therefore
// queues on that lock, and each one counts the active shipments only after the previous one committed.
// Lock order is always driver, then shipment; UpdateStatus locks only the shipment, so no deadlock cycle.
func (r *Repository) Assign(ctx context.Context, shipmentID, driverID int64) (Shipment, error) {
	var out Shipment
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT id FROM drivers WHERE id = $1 FOR UPDATE`, driverID).Scan(&driverID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrDriverNotFound
		}
		if err != nil {
			return err
		}

		var status Status
		var current *int64
		err = tx.QueryRow(ctx, `SELECT status, driver_id FROM shipments WHERE id = $1 FOR UPDATE`, shipmentID).Scan(&status, &current)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status != StatusCreated {
			return fmt.Errorf("%w (current status: %s)", ErrNotAssignable, status)
		}
		if current != nil && *current == driverID {
			out, err = getShipment(ctx, tx, shipmentID) // already assigned to this driver: nothing to change
			return err
		}

		var active int
		if err := tx.QueryRow(ctx,
			`SELECT COUNT(*) FROM shipments WHERE driver_id = $1 AND status IN ('created', 'picked_up', 'in_transit')`,
			driverID).Scan(&active); err != nil {
			return err
		}
		if active >= MaxActivePerDriver {
			return ErrDriverFull
		}

		out, err = scanShipment(tx.QueryRow(ctx,
			`UPDATE shipments SET driver_id = $2, updated_at = NOW() WHERE id = $1 RETURNING `+columns, shipmentID, driverID))
		return err
	})
	return out, err
}
