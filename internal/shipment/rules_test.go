package shipment

import (
	"errors"
	"testing"
)

// Test 1: the status rules (2-4), including the conflict between rule 3 and rule 4.
// Pure function, so every case is cheap to list and runs without a database.
func TestCheckTransition(t *testing.T) {
	cases := []struct {
		name      string
		from, to  Status
		hasDriver bool
		want      error
	}{
		{"normal: created to picked_up", StatusCreated, StatusPickedUp, true, nil},
		{"normal: picked_up to in_transit", StatusPickedUp, StatusInTransit, true, nil},
		{"normal: in_transit to delivered", StatusInTransit, StatusDelivered, true, nil},
		{"skip a step", StatusCreated, StatusInTransit, true, ErrInvalidTransition},
		{"skip to delivered", StatusPickedUp, StatusDelivered, true, ErrInvalidTransition},
		{"go backwards", StatusInTransit, StatusPickedUp, true, ErrInvalidTransition},
		{"same status again", StatusPickedUp, StatusPickedUp, true, ErrInvalidTransition},
		{"cancel from created", StatusCreated, StatusCancelled, false, nil},
		{"cancel from picked_up", StatusPickedUp, StatusCancelled, true, nil},
		{"cancel once in_transit (rule 4 wins over rule 3)", StatusInTransit, StatusCancelled, true, ErrInvalidTransition},
		{"cancel after delivered", StatusDelivered, StatusCancelled, true, ErrInvalidTransition},
		{"cancelled is final", StatusCancelled, StatusPickedUp, true, ErrInvalidTransition},
		{"pick up without a driver", StatusCreated, StatusPickedUp, false, ErrDriverRequired},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := CheckTransition(c.from, c.to, c.hasDriver)
			if c.want == nil && err != nil {
				t.Fatalf("want allowed, got %v", err)
			}
			if c.want != nil && !errors.Is(err, c.want) {
				t.Fatalf("want %v, got %v", c.want, err)
			}
		})
	}
}
