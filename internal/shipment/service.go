package shipment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

const (
	defaultLimit  = 20
	maxLimit      = 100
	maxTextLength = 100
	maxWeightKg   = 100000 // above this is almost certainly a typo; NUMERIC(10,2) itself allows far more
	maxKeyLength  = 255
)

// Service validates input and normalises it before it reaches the repository.
type Service struct {
	repo *Repository
}

func NewService(repo *Repository) *Service {
	return &Service{repo: repo}
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidInput, fmt.Sprintf(format, args...))
}

func (s *Service) Create(ctx context.Context, in CreateInput, key string) (Shipment, bool, error) {
	in.Origin = strings.TrimSpace(in.Origin)
	in.Destination = strings.TrimSpace(in.Destination)
	in.WeightKg = math.Round(in.WeightKg*100) / 100 // the column keeps 2 decimals; hash what is stored

	switch {
	case in.Origin == "" || in.Destination == "":
		return Shipment{}, false, invalid("origin and destination are required")
	case utf8.RuneCountInString(in.Origin) > maxTextLength || utf8.RuneCountInString(in.Destination) > maxTextLength:
		return Shipment{}, false, invalid("origin and destination must be at most %d characters", maxTextLength)
	case strings.EqualFold(in.Origin, in.Destination):
		return Shipment{}, false, invalid("origin and destination must be different")
	case in.WeightKg <= 0 || in.WeightKg > maxWeightKg:
		return Shipment{}, false, invalid("weight_kg must be more than 0 and at most %d", maxWeightKg)
	}

	key = strings.TrimSpace(key)
	if len(key) > maxKeyLength {
		return Shipment{}, false, invalid("Idempotency-Key must be at most %d characters", maxKeyLength)
	}
	return s.repo.Create(ctx, in, key, requestHash(in))
}

// requestHash fingerprints the normalised body, so the same key with a different body can be detected.
func requestHash(in CreateInput) string {
	b, _ := json.Marshal(in) // a struct of strings and a float always marshals
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (s *Service) Get(ctx context.Context, id int64) (Shipment, error) {
	return s.repo.Get(ctx, id)
}

// List fills in paging defaults and returns the filter actually used, so the response can echo it.
func (s *Service) List(ctx context.Context, f ListFilter) ([]Shipment, ListFilter, int, error) {
	if f.Status != "" && !f.Status.Valid() {
		return nil, f, 0, invalid("unknown status %q", f.Status)
	}
	if f.Page < 1 {
		f.Page = 1
	}
	if f.Limit < 1 {
		f.Limit = defaultLimit
	}
	f.Limit = min(f.Limit, maxLimit)

	list, total, err := s.repo.List(ctx, f)
	if list == nil {
		list = []Shipment{} // JSON [] instead of null
	}
	return list, f, total, err
}

func (s *Service) UpdateStatus(ctx context.Context, id int64, in StatusInput) (Shipment, error) {
	if !in.Status.Valid() {
		return Shipment{}, invalid("unknown status %q", in.Status)
	}
	return s.repo.UpdateStatus(ctx, id, in.Status)
}

func (s *Service) Assign(ctx context.Context, id int64, in AssignInput) (Shipment, error) {
	if in.DriverID < 1 {
		return Shipment{}, invalid("driver_id is required and must be a positive number")
	}
	return s.repo.Assign(ctx, id, in.DriverID)
}
