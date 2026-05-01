package reservation

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
)

func TestReserveThenTake(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	store := New(rdb)
	record, err := store.Reserve(context.Background(), "u1", "spend", 0.25, time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	got, err := store.Take(context.Background(), record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil {
		t.Fatal("expected reservation to be found")
	}
	if got.Rule != "spend" || got.Key != "u1" || got.ReservedCost != 0.25 {
		t.Fatalf("unexpected reservation: %+v", got)
	}

	got, err = store.Take(context.Background(), record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Fatal("expected second take to be nil")
	}
}
