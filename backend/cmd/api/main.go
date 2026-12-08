package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/Saurabh-1785/chainlens/backend/internal/api"
	"github.com/Saurabh-1785/chainlens/backend/internal/chain"
	"github.com/Saurabh-1785/chainlens/backend/internal/config"
	"github.com/Saurabh-1785/chainlens/backend/internal/engine"
	"github.com/Saurabh-1785/chainlens/backend/internal/store"
	"github.com/redis/go-redis/v9"
)

func main() {
	if err := run(); err != nil {
		slog.Error("API stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 15*time.Second)
	db, err := store.Open(startup, cfg.DatabaseURL)
	cancel()
	if err != nil {
		return err
	}
	defer db.Close()

	gno, err := chain.DialGno(cfg.GnoRPC, cfg.GnoIndexer, cfg.RPCTimeout)
	if err != nil {
		return fmt.Errorf("invalid Gno RPC configuration")
	}
	defer gno.Close()
	ethereum, err := chain.DialEVM(ctx, cfg.EthereumRPC, "ETH")
	if err != nil {
		return fmt.Errorf("invalid Ethereum RPC configuration")
	}
	defer ethereum.Close()
	polygon, err := chain.DialEVM(ctx, cfg.PolygonRPC, "POL")
	if err != nil {
		return fmt.Errorf("invalid Polygon RPC configuration")
	}
	defer polygon.Close()
	networks := []chain.Network{
		{ID: "gno", Name: "Gno.land", ChainID: cfg.GnoChainID, Currency: "GNOT", Testnet: cfg.GnoChainID != "gnoland-1", Adapter: gno},
		{ID: "ethereum", Name: "Ethereum", ChainID: "1", Currency: "ETH", Adapter: ethereum},
		{ID: "polygon", Name: "Polygon", ChainID: "137", Currency: "POL", Adapter: polygon},
	}

	redisOptions, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return fmt.Errorf("invalid Redis URL")
	}
	redisOptions.ContextTimeoutEnabled = true
	cache := redis.NewClient(redisOptions)
	defer cache.Close()
	service := engine.New(db, cache, networks, engine.Options{
		GnoIndexer: cfg.GnoIndexer, EthereumIndexer: cfg.EthereumIndexer, PolygonIndexer: cfg.PolygonIndexer,
		BlockscoutKey: cfg.BlockscoutKey, PriceURL: cfg.PriceURL, PriceKey: cfg.PriceKey,
		Interval: cfg.IndexInterval, SnapshotInterval: cfg.SnapshotInterval, Timeout: cfg.RPCTimeout,
	})
	handler := api.New(db, networks, cfg.RPCTimeout, service)
	var workers sync.WaitGroup
	defer func() {
		stop()
		workers.Wait()
	}()
	workers.Go(func() { service.RunIndexer(ctx) })
	workers.Go(func() { service.RunOutbox(ctx) })
	workers.Go(func() { service.RunSecurity(ctx) })

	server := &http.Server{
		Addr:              cfg.Address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      cfg.RPCTimeout + 5*time.Second,
		IdleTimeout:       60 * time.Second,
	}
	done := make(chan error, 1)
	go func() {
		slog.Info("API listening", "address", server.Addr)
		done <- server.ListenAndServe()
	}()

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			return err
		}
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}
