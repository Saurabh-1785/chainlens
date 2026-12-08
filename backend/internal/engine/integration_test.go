package engine

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/Saurabh-1785/chainlens/backend/internal/data"
	"github.com/Saurabh-1785/chainlens/backend/internal/store"
	"github.com/redis/go-redis/v9"
)

func TestPostgresRedisIncidentPipeline(t *testing.T) {
	databaseURL, redisURL := os.Getenv("CHAINLENS_TEST_DATABASE"), os.Getenv("CHAINLENS_TEST_REDIS")
	if databaseURL == "" || redisURL == "" {
		t.Skip("set CHAINLENS_TEST_DATABASE and CHAINLENS_TEST_REDIS to disposable services")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	db, err := store.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	options, err := redis.ParseURL(redisURL)
	if err != nil {
		t.Fatal(err)
	}
	cache := redis.NewClient(options)
	defer cache.Close()
	if err := cache.Ping(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	workerContext, stop := context.WithCancel(ctx)
	var workers sync.WaitGroup
	defer func() { stop(); workers.Wait() }()
	service := New(db, cache, nil, Options{})
	workers.Go(func() { service.RunOutbox(workerContext) })
	workers.Go(func() { service.RunSecurity(workerContext) })

	wallet, err := db.CreateWallet(ctx, data.Wallet{Network: "gno", ChainID: "test", Address: "integration-example", Low: "10"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.DeleteWallet(ctx, wallet.ID)
	if _, err := db.CreateWallet(ctx, wallet); !errors.Is(err, store.ErrDuplicate) {
		t.Fatalf("watchlist duplicate: %v", err)
	}
	initial, err := db.PortfolioVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	current := data.State{Wallet: wallet, BalanceReady: true, Updated: time.Now().UTC(),
		Assets: []data.Asset{{Symbol: "GNOT", Amount: "1"}}}
	for range 2 {
		if err := db.SaveState(ctx, current); err != nil {
			t.Fatal(err)
		}
	}
	older := current
	older.Updated = older.Updated.Add(-time.Minute)
	if err := db.SaveState(ctx, older); err != nil {
		t.Fatal(err)
	}
	if version, err := db.PortfolioVersion(ctx); err != nil || version != initial+2 {
		t.Fatalf("cache version was not invalidated or an older result was written: version=%d error=%v", version, err)
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		alerts, err := db.Incidents(ctx)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, alert := range alerts {
			if alert.WalletID == wallet.ID && alert.Rule == "low_balance" && alert.Severity == "medium" {
				count++
			}
		}
		if count == 1 {
			length, err := cache.XLen(ctx, stream).Result()
			if err == nil && length == 0 {
				break
			}
		}
		select {
		case <-ctx.Done():
			t.Fatal("security events were not processed and acknowledged")
		case <-ticker.C:
		}
	}
}
