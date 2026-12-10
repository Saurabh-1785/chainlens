package config

import (
	"fmt"
	"os"
	"time"
)

const defaultGnoRPC = "https://rpc.onyx.testnets.gno.land:443"

type Config struct {
	AITarget         string
	ToolsAddr        string
	KeeperHome       string
	KeeperName       string
	KeeperPassword   string
	Address          string
	DatabaseURL      string
	RPCTimeout       time.Duration
	GnoRPC           string
	GnoIndexer       string
	GnoChainID       string
	EthereumRPC      string
	PolygonRPC       string
	RedisURL         string
	EthereumIndexer  string
	PolygonIndexer   string
	BlockscoutKey    string
	PriceURL         string
	PriceKey         string
	IndexInterval    time.Duration
	SnapshotInterval time.Duration
}

func Load() (Config, error) {
	cfg := Config{
		AITarget:       value("AI_GRPC_TARGET", "127.0.0.1:9091"),
		ToolsAddr:      value("GO_TOOLS_ADDR", "127.0.0.1:9092"),
		KeeperHome:     os.Getenv("AUTOMATION_KEEPER_HOME"),
		KeeperName:     os.Getenv("AUTOMATION_KEEPER_NAME"),
		KeeperPassword: os.Getenv("AUTOMATION_KEEPER_PASSWORD_FILE"),
		Address:        value("API_ADDR", "127.0.0.1:8080"),
		DatabaseURL:    value("DATABASE_URL", "postgres://chainlens:chainlens@127.0.0.1:5432/chainlens?sslmode=disable"),
		GnoRPC:         value("GNO_RPC_URL", defaultGnoRPC),
		GnoChainID:     value("GNO_CHAIN_ID", "onyx-1"),
		EthereumRPC:    value("ETHEREUM_RPC_URL", "https://ethereum-rpc.publicnode.com"),
		PolygonRPC:     value("POLYGON_RPC_URL", "https://polygon-bor-rpc.publicnode.com"),
		RedisURL:       value("REDIS_URL", "redis://127.0.0.1:6379/0"),
		BlockscoutKey:  os.Getenv("BLOCKSCOUT_API_KEY"),
		PriceURL:       value("COINGECKO_URL", "https://api.coingecko.com/api/v3"),
		PriceKey:       os.Getenv("COINGECKO_DEMO_API_KEY"),
	}
	timeout, err := time.ParseDuration(value("RPC_TIMEOUT", "15s"))
	if err != nil || timeout <= 0 {
		return Config{}, fmt.Errorf("RPC_TIMEOUT must be a positive duration")
	}
	if indexer, set := os.LookupEnv("GNO_INDEXER_URL"); set {
		cfg.GnoIndexer = indexer
	} else if cfg.GnoRPC == defaultGnoRPC {
		cfg.GnoIndexer = "https://indexer.onyx.testnets.gno.land/graphql/query"
	}
	ethereumIndexer, polygonIndexer := "https://eth.blockscout.com", "https://polygon.blockscout.com"
	if cfg.BlockscoutKey != "" {
		ethereumIndexer, polygonIndexer = "https://api.blockscout.com/1", "https://api.blockscout.com/137"
	}
	cfg.EthereumIndexer = value("ETHEREUM_INDEXER_URL", ethereumIndexer)
	cfg.PolygonIndexer = value("POLYGON_INDEXER_URL", polygonIndexer)
	if cfg.IndexInterval, err = time.ParseDuration(value("INDEX_INTERVAL", "5m")); err != nil || cfg.IndexInterval < time.Second {
		return Config{}, fmt.Errorf("INDEX_INTERVAL must be at least one second")
	}
	if cfg.SnapshotInterval, err = time.ParseDuration(value("SNAPSHOT_INTERVAL", "1h")); err != nil || cfg.SnapshotInterval < time.Second {
		return Config{}, fmt.Errorf("SNAPSHOT_INTERVAL must be at least one second")
	}
	cfg.RPCTimeout = timeout
	return cfg, nil
}

func value(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
