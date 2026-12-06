package config

import (
	"fmt"
	"os"
	"time"
)

const defaultGnoRPC = "https://rpc.onyx.testnets.gno.land:443"

type Config struct {
	Address     string
	DatabaseURL string
	RPCTimeout  time.Duration
	GnoRPC      string
	GnoIndexer  string
	GnoChainID  string
	EthereumRPC string
	PolygonRPC  string
}

func Load() (Config, error) {
	cfg := Config{
		Address:     value("API_ADDR", "127.0.0.1:8080"),
		DatabaseURL: value("DATABASE_URL", "postgres://chainlens:chainlens@127.0.0.1:5432/chainlens?sslmode=disable"),
		GnoRPC:      value("GNO_RPC_URL", defaultGnoRPC),
		GnoChainID:  value("GNO_CHAIN_ID", "onyx-1"),
		EthereumRPC: value("ETHEREUM_RPC_URL", "https://ethereum-rpc.publicnode.com"),
		PolygonRPC:  value("POLYGON_RPC_URL", "https://polygon-bor-rpc.publicnode.com"),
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
	cfg.RPCTimeout = timeout
	return cfg, nil
}

func value(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
