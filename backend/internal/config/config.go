package config

import (
	"fmt"
	"os"
	"time"
)

type Config struct {
	Address     string
	DatabaseURL string
	RPCTimeout  time.Duration
}

func Load() (Config, error) {
	cfg := Config{
		Address:     value("API_ADDR", "127.0.0.1:8080"),
		DatabaseURL: value("DATABASE_URL", "postgres://chainlens:chainlens@127.0.0.1:5432/chainlens?sslmode=disable"),
	}
	timeout, err := time.ParseDuration(value("RPC_TIMEOUT", "15s"))
	if err != nil || timeout <= 0 {
		return Config{}, fmt.Errorf("RPC_TIMEOUT must be a positive duration")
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
