package chain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGnoIndexedTransaction(t *testing.T) {
	const encoded = "aoYKnoOH1JpNcxqKXVu+nkBeioU8LqSK1sLu4GJseLU="
	const canonical = "6a860a9e8387d49a4d731a8a5d5bbe9e405e8a853c2ea48ad6c2eee0626c78b5"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Query     string
			Variables map[string]string
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || !strings.Contains(request.Query, "hash: {eq: $hash}") {
			http.Error(w, "invalid indexer request", http.StatusBadRequest)
			return
		}
		if request.Variables["hash"] != encoded {
			fmt.Fprint(w, `{"errors":[{"message":"item not found in storage"}],"data":{"getTransactions":null}}`)
			return
		}
		fmt.Fprintf(w, `{"data":{"getTransactions":[{"hash":%q,"block_height":17992,"gas_used":1237115,"success":true}]}}`, encoded)
	}))
	defer server.Close()

	adapter, err := DialGno(server.URL, server.URL, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = adapter.Close() })

	for _, hash := range []string{encoded, canonical} {
		tx, err := adapter.GetTransaction(t.Context(), hash)
		if err != nil {
			t.Fatal(err)
		}
		if tx.Hash != canonical || tx.Status != "success" || tx.BlockHeight == nil || *tx.BlockHeight != 17992 {
			t.Errorf("unexpected transaction for %s: %+v", hash, tx)
		}
	}
	_, err = adapter.GetTransaction(t.Context(), strings.Repeat("0", 64))
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing transaction: got %v, want ErrNotFound", err)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = adapter.GetTransaction(cancelled, canonical)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled transaction lookup: got %v, want context.Canceled", err)
	}
}
