//go:build integration

package postgres

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestDBOpenAndPing(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		url = "postgres://throttle:throttle@localhost:5432/throttle?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	db, err := Open(ctx, Config{URL: url})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
}
