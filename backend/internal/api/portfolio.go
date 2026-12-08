package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/Saurabh-1785/chainlens/backend/internal/chain"
	"github.com/Saurabh-1785/chainlens/backend/internal/data"
	"github.com/Saurabh-1785/chainlens/backend/internal/engine"
	"github.com/Saurabh-1785/chainlens/backend/internal/store"
	"github.com/graphql-go/graphql"
	"github.com/jackc/pgx/v5"
)

func registerPortfolio(mux *http.ServeMux, service *engine.Service, timeout time.Duration) {
	handle := func(pattern string, action func(http.ResponseWriter, *http.Request) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()
			w.Header().Set("Cache-Control", "no-store")
			if err := action(w, r.WithContext(ctx)); err != nil {
				writeDataError(w, err)
			}
		})
	}

	handle("GET /api/v1/wallets", func(w http.ResponseWriter, r *http.Request) error {
		result, err := service.Store.States(r.Context())
		if err == nil {
			for i := range result {
				result[i].Activity = nil
			}
			writeJSON(w, http.StatusOK, result)
		}
		return err
	})
	handle("POST /api/v1/wallets", func(w http.ResponseWriter, r *http.Request) error {
		var wallet data.Wallet
		if !decodeBody(w, r, &wallet) {
			return nil
		}
		if err := service.NormalizeWallet(&wallet); err != nil {
			return err
		}
		wallet, err := service.Store.CreateWallet(r.Context(), wallet)
		if err == nil {
			service.Refresh()
			writeJSON(w, http.StatusCreated, wallet)
		}
		return err
	})
	handle("PUT /api/v1/wallets/{id}", func(w http.ResponseWriter, r *http.Request) error {
		id, err := walletID(r.PathValue("id"))
		if err != nil {
			return err
		}
		var preferences data.Wallet
		if !decodeBody(w, r, &preferences) {
			return nil
		}
		if err := engine.ValidatePreferences(&preferences); err != nil {
			return err
		}
		wallet, err := service.Store.UpdateWallet(r.Context(), id, preferences.Label, preferences.Low, preferences.Large)
		if err == nil {
			service.Refresh()
			writeJSON(w, http.StatusOK, wallet)
		}
		return err
	})
	handle("DELETE /api/v1/wallets/{id}", func(w http.ResponseWriter, r *http.Request) error {
		id, err := walletID(r.PathValue("id"))
		if err != nil {
			return err
		}
		if err := service.Store.DeleteWallet(r.Context(), id); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
	handle("POST /api/v1/portfolio/refresh", func(w http.ResponseWriter, r *http.Request) error {
		if !decodeBody(w, r, &struct{}{}) {
			return nil
		}
		service.Refresh()
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
		return nil
	})
	handle("GET /api/v1/portfolio", func(w http.ResponseWriter, r *http.Request) error {
		result, err := service.Portfolio(r.Context())
		if err == nil {
			for i := range result.Wallets {
				result.Wallets[i].Activity = nil
			}
			writeJSON(w, http.StatusOK, result)
		}
		return err
	})
	handle("GET /api/v1/history", func(w http.ResponseWriter, r *http.Request) error {
		var id int64
		if raw := r.URL.Query().Get("wallet"); raw != "" {
			var err error
			id, err = walletID(raw)
			if err != nil {
				return err
			}
		}
		txs, err := service.Store.History(r.Context(), id)
		if err == nil {
			writeJSON(w, http.StatusOK, txs)
		}
		return err
	})
	handle("GET /api/v1/intelligence/{chain}/{hash}", func(w http.ResponseWriter, r *http.Request) error {
		tx, err := service.Inspect(r.Context(), r.PathValue("chain"), r.PathValue("hash"))
		if err == nil {
			writeJSON(w, http.StatusOK, tx)
		}
		return err
	})
	handle("GET /api/v1/security/incidents", func(w http.ResponseWriter, r *http.Request) error {
		result, err := service.Store.Incidents(r.Context())
		if err == nil {
			writeJSON(w, http.StatusOK, result)
		}
		return err
	})
	handle("GET /api/v1/security/source", func(w http.ResponseWriter, r *http.Request) error {
		result, err := service.Source(r.Context(), r.URL.Query().Get("path"))
		if err == nil {
			writeJSON(w, http.StatusOK, result)
		}
		return err
	})

	schema := portfolioSchema(service)
	handle("POST /api/v1/graphql", func(w http.ResponseWriter, r *http.Request) error {
		var request struct {
			Query         string
			OperationName string
			Variables     map[string]any
		}
		if !decodeBody(w, r, &request) {
			return nil
		}
		result := graphql.Do(graphql.Params{
			Schema: schema, RequestString: request.Query, Context: r.Context(),
			OperationName: request.OperationName, VariableValues: request.Variables,
		})
		writeJSON(w, http.StatusOK, result)
		return nil
	})
}

func walletID(raw string) (int64, error) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id < 1 {
		return 0, chain.ErrInvalidInput
	}
	return id, nil
}

func decodeBody(w http.ResponseWriter, r *http.Request, dest any) bool {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "expected application/json")
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(dest) != nil || decoder.Decode(new(any)) != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid JSON request")
		return false
	}
	return true
}

func writeDataError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, chain.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, chain.ErrNotFound):
		writeError(w, http.StatusNotFound, "record not found")
	case errors.Is(err, store.ErrWalletLimit), errors.Is(err, store.ErrDuplicate):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, http.StatusGatewayTimeout, "request timed out")
	default:
		writeError(w, http.StatusBadGateway, "could not load chain data or complete the request")
	}
}

func portfolioSchema(service *engine.Service) graphql.Schema {
	stringsOnly := func(names ...string) graphql.Fields {
		fields := graphql.Fields{}
		for _, name := range names {
			fields[name] = &graphql.Field{Type: graphql.String}
		}
		return fields
	}
	assetFields := stringsOnly("network", "chain_id", "symbol", "contract", "amount", "value_usd", "share_percent")
	assetFields["decimals"] = &graphql.Field{Type: graphql.Int}
	assetFields["testnet"] = &graphql.Field{Type: graphql.Boolean}
	asset := graphql.NewObject(graphql.ObjectConfig{Name: "Asset", Fields: assetFields})
	snapshot := graphql.NewObject(graphql.ObjectConfig{Name: "Snapshot", Fields: stringsOnly("time", "total_usd")})
	fields := stringsOnly("total_usd", "pricing_issue")
	fields["complete"] = &graphql.Field{Type: graphql.Boolean}
	fields["assets"] = &graphql.Field{Type: graphql.NewList(asset)}
	fields["snapshots"] = &graphql.Field{Type: graphql.NewList(snapshot)}
	fee := graphql.NewObject(graphql.ObjectConfig{Name: "NetworkFee", Fields: stringsOnly("network", "amount")})
	fields["fees"] = &graphql.Field{Type: graphql.NewList(fee)}
	portfolio := graphql.NewObject(graphql.ObjectConfig{Name: "Portfolio", Fields: fields})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{
		Name: "Query", Fields: graphql.Fields{"portfolio": &graphql.Field{
			Type: portfolio,
			Resolve: func(p graphql.ResolveParams) (any, error) {
				result, err := service.Portfolio(p.Context)
				if err != nil {
					return nil, errors.New("portfolio unavailable")
				}
				result.Wallets = nil
				raw, err := json.Marshal(result)
				if err != nil {
					return nil, err
				}
				var response map[string]any
				err = json.Unmarshal(raw, &response)
				if err != nil {
					return nil, err
				}
				fees := []map[string]string{}
				for _, network := range []string{"gno", "ethereum", "polygon"} {
					if amount, ok := result.Fees[network]; ok {
						fees = append(fees, map[string]string{"network": network, "amount": amount})
					}
				}
				response["fees"] = fees
				return response, nil
			},
		}},
	})})
	if err != nil {
		panic(err)
	}
	return schema
}
