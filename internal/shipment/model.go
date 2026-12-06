package shipment

import (
	"errors"
	"fmt"
	"time"
)

type Status string

const (
	StatusCreated   Status = "created"
	StatusPickedUp  Status = "picked_up"
	StatusInTransit Status = "in_transit"
	StatusDelivered Status = "delivered"
	StatusCancelled Status = "cancelled"
)

// MaxActivePerDriver is business rule 5.
const MaxActivePerDriver = 5

func (s Status) Valid() bool {
	switch s {
	case StatusCreated, StatusPickedUp, StatusInTransit, StatusDelivered, StatusCancelled:
		return true
	}
	return false
}

// Active statuses count toward a driver's capacity (rule 5).
func (s Status) Active() bool {
	return s == StatusCreated || s == StatusPickedUp || s == StatusInTransit
}

// next is the only allowed move for each status on the normal flow (rule 2).
var next = map[Status]Status{
	StatusCreated:   StatusPickedUp,
	StatusPickedUp:  StatusInTransit,
	StatusInTransit: StatusDelivered,
}

// CheckTransition applies rules 2-4. hasDriver is needed because a shipment cannot be picked up
// without a driver (an assumption, see DECISIONS.md).
func CheckTransition(from, to Status, hasDriver bool) error {
	switch {
	case from == to:
		return fmt.Errorf("%w: shipment is already %s", ErrInvalidTransition, from)
	case to == StatusCancelled:
		// Rule 3 says "any time before delivered", rule 4 says "not once in_transit".
		// Rule 4 is the stricter, more specific one, so cancel is only allowed from created or picked_up.
		if from == StatusCreated || from == StatusPickedUp {
			return nil
		}
		return fmt.Errorf("%w: cannot cancel a shipment that is %s", ErrInvalidTransition, from)
	case next[from] != to:
		return fmt.Errorf("%w: cannot move from %s to %s", ErrInvalidTransition, from, to)
	case to == StatusPickedUp && !hasDriver:
		return ErrDriverRequired
	}
	return nil
}

var (
	ErrInvalidInput        = errors.New("invalid input")
	ErrNotFound            = errors.New("shipment not found")
	ErrDriverNotFound      = errors.New("driver not found")
	ErrInvalidTransition   = errors.New("invalid status transition")
	ErrDriverRequired      = errors.New("assign a driver before the shipment is picked up")
	ErrNotAssignable       = errors.New("a driver can only be assigned while the shipment is created")
	ErrDriverFull          = fmt.Errorf("driver already has %d active shipments", MaxActivePerDriver)
	ErrIdempotencyMismatch = errors.New("Idempotency-Key was already used with a different request body")
)

type Shipment struct {
	ID          int64          `json:"id"`
	Origin      string         `json:"origin"`
	Destination string         `json:"destination"`
	WeightKg    float64        `json:"weight_kg"`
	DriverID    *int64         `json:"driver_id"`
	Status      Status         `json:"status"`
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
	History     []HistoryEntry `json:"history,omitempty"`
}

// HistoryEntry is one status change (rule 7). FromStatus is nil for the entry written on creation.
type HistoryEntry struct {
	FromStatus *Status  `json:"from_status"`
	ToStatus   Status    `json:"to_status"`
	ChangedAt  time.Time `json:"changed_at"`
}

type CreateInput struct {
	Origin      string  `json:"origin"`
	Destination string  `json:"destination"`
	WeightKg    float64 `json:"weight_kg"`
}

type StatusInput struct {
	Status Status `json:"status"`
}

type AssignInput struct {
	DriverID int64 `json:"driver_id"`
}

type ListFilter struct {
	Status Status
	Page   int
	Limit  int
}
