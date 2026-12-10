package api

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/Saurabh-1785/chainlens/backend/internal/automation"
	"github.com/Saurabh-1785/chainlens/backend/internal/copilot"
	"github.com/gnolang/gno/tm2/pkg/crypto"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func WithWorkflows(base http.Handler, assistant *copilot.Service, realm automation.Realm, keeper string) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", base)
	mux.HandleFunc("POST /api/v1/copilot", func(w http.ResponseWriter, r *http.Request) {
		var input copilot.Input
		if !decodeBody(w, r, &input) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 39*time.Second)
		defer cancel()
		answer, err := assistant.Ask(ctx, input, nil)
		if err != nil {
			switch status.Code(err) {
			case codes.Unavailable:
				writeError(w, http.StatusServiceUnavailable, "Copilot service is unavailable")
			case codes.DeadlineExceeded:
				writeError(w, http.StatusGatewayTimeout, "Copilot request timed out")
			case codes.InvalidArgument:
				writeError(w, http.StatusBadRequest, "invalid Copilot request")
			default:
				writeDataError(w, err)
			}
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, answer)
	})
	mux.HandleFunc("GET /api/v1/copilot/investigations", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		results, err := assistant.Store.Investigations(ctx)
		if err != nil {
			writeDataError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, results)
	})
	mux.HandleFunc("GET /api/v1/automation/config", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"chain_id": realm.ChainID, "realm": realm.Path, "keeper": keeper})
	})
	mux.HandleFunc("POST /api/v1/automation/validate", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			automation.Spec
			Keeper string `json:"keeper"`
		}
		if !decodeBody(w, r, &input) {
			return
		}
		if realm.Path == "" {
			writeError(w, http.StatusServiceUnavailable, "automation is unavailable on this network")
			return
		}
		if err := input.Spec.Validate(time.Now()); err != nil {
			writeDataError(w, err)
			return
		}
		id, err := crypto.AddressFromBech32(input.Keeper)
		if err != nil || id.IsZero() || crypto.AddressToBech32(id) != input.Keeper {
			writeError(w, http.StatusBadRequest, "provide a canonical Gno keeper address")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"realm": realm.Path, "function": "Authorize",
			"args": []string{input.Recipient, input.Keeper, input.Amount, input.Max, input.Total,
				input.Interval, "0", input.Expires}})
	})
	mux.HandleFunc("GET /api/v1/automation/policies", func(w http.ResponseWriter, r *http.Request) {
		after, ok := readOffset(w, r)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		policies, err := realm.Policies(ctx, after)
		if err != nil {
			writeDataError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, policies)
	})
	mux.HandleFunc("GET /api/v1/automation/policies/{id}/audit", func(w http.ResponseWriter, r *http.Request) {
		id, err := walletID(r.PathValue("id"))
		if err != nil {
			writeDataError(w, err)
			return
		}
		offset, ok := readOffset(w, r)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		records, err := realm.Audit(ctx, id, offset)
		if err != nil {
			writeDataError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, records)
	})
	return mux
}

func readOffset(w http.ResponseWriter, r *http.Request) (int64, bool) {
	raw := r.URL.Query().Get("after")
	if raw == "" {
		return 0, true
	}
	index, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || index < 0 {
		writeError(w, http.StatusBadRequest, "expected a nonnegative pagination offset")
		return 0, false
	}
	return index, true
}
