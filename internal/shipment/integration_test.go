package shipment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5/pgxpool"

	"shipment-tracking/internal/db"
)

// Tests 2 and 3 need a real Postgres: they check row locks and unique constraints,
// which a fake repository cannot show. Run them with `make test` (uses the app_test database).
func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; start Postgres with `docker compose up -d` and run `make test`")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

func newDriver(t *testing.T, pool *pgxpool.Pool) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(), `INSERT INTO drivers (name) VALUES ('test driver') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// warmPool opens n connections up front. Opening a connection takes milliseconds, which would make
// the "concurrent" requests run one after another and hide the race the test is looking for.
func warmPool(t *testing.T, pool *pgxpool.Pool, n int) {
	t.Helper()
	conns := make([]*pgxpool.Conn, 0, n)
	for range n {
		c, err := pool.Acquire(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, c)
	}
	for _, c := range conns {
		c.Release()
	}
}

// Test 2: rule 5 under rule 8. A driver with no shipments receives 10 assign requests for 10 different
// shipments at the same moment. Exactly 5 may succeed.
// Checked by removing the driver row lock in Repository.Assign: all 10 requests then read a stale count
// and the driver ends up with 10 active shipments, so this test fails.
// (Starting the driver at 4 active did not reliably expose the race in my runs, so the test starts at 0.)
func TestAssign_ConcurrentRequestsNeverExceedDriverCapacity(t *testing.T) {
	pool := testPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	driverID := newDriver(t, pool)

	newShipment := func() int64 {
		s, _, err := repo.Create(ctx, CreateInput{Origin: "Jakarta", Destination: "Bandung", WeightKg: 10}, "", "")
		if err != nil {
			t.Fatal(err)
		}
		return s.ID
	}

	const requests = 10
	ids := make([]int64, requests)
	for i := range ids {
		ids[i] = newShipment()
	}
	warmPool(t, pool, requests)

	var wg sync.WaitGroup
	results := make(chan error, requests)
	start := make(chan struct{})
	for _, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start // release all goroutines together to maximise overlap
			_, err := repo.Assign(ctx, id, driverID)
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	succeeded := 0
	for err := range results {
		switch {
		case err == nil:
			succeeded++
		case !errors.Is(err, ErrDriverFull):
			t.Errorf("unexpected error: %v", err)
		}
	}
	if succeeded != MaxActivePerDriver {
		t.Errorf("%d assigns succeeded, want exactly %d", succeeded, MaxActivePerDriver)
	}

	var active int
	if err := pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM shipments WHERE driver_id = $1 AND status IN ('created', 'picked_up', 'in_transit')`,
		driverID).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if active != MaxActivePerDriver {
		t.Errorf("driver has %d active shipments, want %d", active, MaxActivePerDriver)
	}
}

// Test 3: rule 6 through the real HTTP handler. A client retries the same request (same key) many times
// at once, e.g. after a timeout: only one shipment may exist and every response must point to it.
// Then the same key with a different body must be refused instead of silently returning the old shipment.
func TestCreate_IdempotencyKey(t *testing.T) {
	pool := testPool(t)
	app := fiber.New(fiber.Config{ErrorHandler: ErrorHandler})
	NewHandler(NewService(NewRepository(pool))).Register(app)

	key := fmt.Sprintf("test-%d", time.Now().UnixNano())
	post := func(body string) (int, map[string]any) {
		req := httptest.NewRequest(http.MethodPost, "/shipments", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Error(err)
			return 0, nil
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	const requests = 10
	body := `{"origin":"Jakarta","destination":"Surabaya","weight_kg":12.5}`
	var wg sync.WaitGroup
	ids := make(chan any, requests)
	for range requests {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, out := post(body)
			if code != http.StatusCreated {
				t.Errorf("status %d, want 201: %v", code, out)
				return
			}
			ids <- out["data"].(map[string]any)["id"]
		}()
	}
	wg.Wait()
	close(ids)

	var first any
	for id := range ids {
		if first == nil {
			first = id
		} else if id != first {
			t.Errorf("got shipment ids %v and %v for the same key, want one", first, id)
		}
	}

	var stored int
	if err := pool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM idempotency_keys k JOIN shipments s ON s.id = k.shipment_id WHERE k.key = $1`, key).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 1 {
		t.Errorf("%d shipments stored for the key, want 1", stored)
	}

	code, out := post(`{"origin":"Jakarta","destination":"Surabaya","weight_kg":99}`)
	if code != http.StatusUnprocessableEntity {
		t.Errorf("same key with a different body: status %d, want 422: %v", code, out)
	}
}
