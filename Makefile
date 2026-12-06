TEST_DATABASE_URL ?= postgres://app:app@localhost:5433/app_test?sslmode=disable

.PHONY: db run test mis reset

db:     ## start Postgres (databases app, app_test and mis)
	docker compose up -d --wait db

run:    ## run the API on :8080
	go run ./cmd/api

test:   ## unit + integration tests (needs `make db`)
	TEST_DATABASE_URL=$(TEST_DATABASE_URL) go test -race -count=1 ./...

mis:    ## psql into the Bagian C database
	docker compose exec db psql -U app -d mis

reset:  ## stop Postgres and delete all data
	docker compose down -v
