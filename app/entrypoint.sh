#!/bin/sh
set -eu

DATABASE_URL="postgres://${POSTGRES_USER}:${POSTGRES_PASSWORD}@${POSTGRES_HOST}:${POSTGRES_PORT}/${POSTGRES_DB}?sslmode=disable"

migrate -path=/app/migrations -database="$DATABASE_URL" up
exec ./tili-backend