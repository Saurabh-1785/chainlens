package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Saurabh-1785/chainlens/backend/internal/chain"
	"github.com/Saurabh-1785/chainlens/backend/internal/store"
)

type testDatabase struct {
	saved []store.Observation
	err   error
}

func (db *testDatabase) Ping(context.Context) error { return db.err }

func (db *testDatabase) Save(_ context.Context, observation store.Observation) error {
	if db.err != nil {
		return db.err
	}
	db.saved = append(db.saved, observation)
	return nil
}

type testChain struct{ chain.ChainAdapter }

func (testChain) GetTransaction(_ context.Context, hash string) (chain.Transaction, error) {
	if hash == "missing" {
		return chain.Transaction{}, chain.ErrNotFound
	}
	if hash != "base64/+" {
		return chain.Transaction{}, chain.ErrInvalidInput
	}
	return chain.Transaction{Hash: "canonical", Status: "success"}, nil
}

func TestTransactionRoutePersistsCanonicalHash(t *testing.T) {
	db := &testDatabase{}
	handler := New(db, []chain.Network{{ID: "gno", ChainID: "onyx-1", Adapter: testChain{}}}, time.Second)
	request := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/chains/"+path, nil))
		return recorder
	}

	for _, test := range []struct {
		path   string
		status int
	}{
		{"gno/transactions/base64%2F%2B", http.StatusOK},
		{"gno/transactions/missing", http.StatusNotFound},
		{"gno/transactions/invalid", http.StatusBadRequest},
		{"gno/blocks/-1", http.StatusBadRequest},
		{"unknown/transactions/base64%2F%2B", http.StatusNotFound},
	} {
		if response := request(test.path); response.Code != test.status {
			t.Errorf("%s got %d, want %d. Body: %s", test.path, response.Code, test.status, response.Body)
		}
	}
	if len(db.saved) != 1 {
		t.Fatalf("saved %d observations, want 1", len(db.saved))
	}
	if got := db.saved[0]; got.ChainID != "onyx-1" || got.Kind != "transaction" || got.Identifier != "canonical" {
		t.Errorf("unexpected observation: %+v", got)
	}

	db.err = errors.New("database down")
	if response := request("gno/transactions/base64%2F%2B"); response.Code != http.StatusServiceUnavailable {
		t.Errorf("database failure got %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
}
