package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/Saurabh-1785/chainlens/backend/internal/chain"
	"github.com/Saurabh-1785/chainlens/backend/internal/engine"
	"github.com/Saurabh-1785/chainlens/backend/internal/store"
)

type database interface {
	Ping(context.Context) error
	Save(context.Context, store.Observation) error
}

type lookup func(context.Context, chain.ChainAdapter, *http.Request) (payload any, identifier string, err error)

func New(db database, networks []chain.Network, timeout time.Duration, extra ...*engine.Service) http.Handler {
	var service *engine.Service
	if len(extra) != 0 {
		service = extra[0]
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if err := db.Ping(ctx); err != nil {
			writeError(w, http.StatusServiceUnavailable, "database unavailable")
			return
		}
		if service != nil && service.Ping(ctx) != nil {
			writeError(w, http.StatusServiceUnavailable, "redis unavailable")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/v1/chains", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, networks)
	})

	byID := make(map[string]chain.Network, len(networks))
	for _, network := range networks {
		byID[network.ID] = network
	}
	register := func(path, kind string, fetch lookup) {
		mux.HandleFunc("GET /api/v1/chains/{chain}/"+path, func(w http.ResponseWriter, r *http.Request) {
			network, ok := byID[r.PathValue("chain")]
			if !ok {
				writeError(w, http.StatusNotFound, "unknown chain")
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()
			payload, identifier, err := fetch(ctx, network.Adapter, r)
			if err != nil {
				switch {
				case errors.Is(err, chain.ErrInvalidInput):
					writeError(w, http.StatusBadRequest, err.Error())
				case errors.Is(err, chain.ErrNotFound):
					writeError(w, http.StatusNotFound, kind+" not found")
				case errors.Is(err, context.DeadlineExceeded), errors.Is(ctx.Err(), context.DeadlineExceeded):
					writeError(w, http.StatusGatewayTimeout, "chain lookup timed out")
				default:
					// Provider errors can contain credentials from the configured endpoint.
					writeError(w, http.StatusBadGateway, "chain provider could not complete the lookup")
				}
				return
			}
			if identifier != "" {
				saveCtx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
				defer cancel()
				err := db.Save(saveCtx, store.Observation{
					ChainID: network.ChainID, Kind: kind, Identifier: identifier, Payload: payload,
				})
				if err != nil {
					slog.Error("save chain observation", "chain", network.ID, "kind", kind, "error", err)
					writeError(w, http.StatusServiceUnavailable, "could not store chain data")
					return
				}
			}
			w.Header().Set("Cache-Control", "no-store")
			writeJSON(w, http.StatusOK, payload)
		})
	}
	register("height", "height", func(ctx context.Context, adapter chain.ChainAdapter, _ *http.Request) (any, string, error) {
		height, err := adapter.GetLatestHeight(ctx)
		return map[string]uint64{"height": height}, "", err
	})
	register("balances/{address}", "balance", func(ctx context.Context, adapter chain.ChainAdapter, r *http.Request) (any, string, error) {
		balance, err := adapter.GetBalance(ctx, r.PathValue("address"))
		return balance, balance.Address, err
	})
	register("blocks/{height}", "block", func(ctx context.Context, adapter chain.ChainAdapter, r *http.Request) (any, string, error) {
		height, err := strconv.ParseUint(r.PathValue("height"), 10, 64)
		if err != nil {
			return nil, "", fmt.Errorf("%w: expected an unsigned decimal block height", chain.ErrInvalidInput)
		}
		block, err := adapter.GetBlock(ctx, height)
		return block, strconv.FormatUint(block.Height, 10), err
	})
	register("transactions/{hash}", "transaction", func(ctx context.Context, adapter chain.ChainAdapter, r *http.Request) (any, string, error) {
		transaction, err := adapter.GetTransaction(ctx, r.PathValue("hash"))
		return transaction, transaction.Hash, err
	})
	if service != nil {
		registerPortfolio(mux, service, timeout)
	}
	return mux
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
