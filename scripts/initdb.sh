#!/bin/sh
# Runs once, when the Postgres volume is first created.
# app      -> the API (tables created by the API's migrations on start)
# app_test -> integration tests
# mis      -> Bagian C, loaded with mis/schema.sql + mis/seed.sql
set -e
psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c 'CREATE DATABASE app_test' -c 'CREATE DATABASE mis'
psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d mis -f /mis/schema.sql -f /mis/seed.sql
