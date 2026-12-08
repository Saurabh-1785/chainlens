package engine

import (
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Saurabh-1785/chainlens/backend/internal/chain"
	"github.com/Saurabh-1785/chainlens/backend/internal/data"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
)

func TestAggregateExactFeesAndTestnetExclusion(t *testing.T) {
	tx := data.Activity{Network: "ethereum", Fee: "100", Transaction: chain.Transaction{Hash: "hash", From: "alice"}}
	e := data.Asset{Network: "ethereum", ChainID: "1", Symbol: "ETH", Decimals: 18, Amount: "1000000000000000001"}
	g := data.Asset{Network: "gno", ChainID: "onyx-1", Symbol: "GNOT", Testnet: true, Decimals: 6, Amount: "90000000000000"}
	first := data.State{Wallet: data.Wallet{Address: "alice", ChainID: "1"}, BalanceReady: true, Assets: []data.Asset{e}, Activity: []data.Activity{tx}}
	second := data.State{Wallet: data.Wallet{Address: "bob", ChainID: "1"}, BalanceReady: true, Assets: []data.Asset{e}, Activity: []data.Activity{tx}}
	prices := map[string]json.Number{"ethereum": "1500.01"}
	result := aggregate([]data.State{first, second, {BalanceReady: true, Assets: []data.Asset{g}}}, prices)
	if !result.Complete || result.TotalUSD != "3000.02" || result.Fees["ethereum"] != "100" {
		t.Fatalf("unexpected aggregate: %+v", result)
	}
	if result.Assets[0].Amount != "2000000000000000002" || result.Assets[1].ValueUSD != nil {
		t.Fatalf("unexpected asset detail: %+v", result.Assets)
	}
	unpriced := aggregate([]data.State{first}, nil)
	if unpriced.Complete || unpriced.Assets[0].ValueUSD != nil {
		t.Fatalf("missing mainnet quote must leave a partial valuation: %+v", unpriced)
	}
}

func TestDecodeEVMAndReceiptLogs(t *testing.T) {
	owner := common.HexToAddress("0x01")
	spender := common.HexToAddress("0x02")
	token := common.HexToAddress("0x03")
	raw, err := erc20.Pack("approve", spender, maxAllowance)
	if err != nil {
		t.Fatal(err)
	}
	ops := decodeEVM(raw, owner.Hex(), token.Hex(), "0", "", true)
	if len(ops) != 1 || ops[0].Kind != "approval" || ops[0].Spender != spender.Hex() || ops[0].Amount != maxAllowance.String() {
		t.Fatalf("approval not decoded: %+v", ops)
	}
	log := types.Log{Address: token, Topics: []common.Hash{approvalTopic, common.BytesToHash(owner.Bytes()), common.BytesToHash(spender.Bytes())},
		Data: common.LeftPadBytes(big.NewInt(22).Bytes(), 32)}
	if operation, ok := decodeLog(&log, owner.Hex()); !ok || operation.Amount != "22" || operation.Kind != "approval" {
		t.Fatalf("receipt log not decoded: %+v", operation)
	}
	log.Topics = append(log.Topics, common.Hash{})
	if _, ok := decodeLog(&log, owner.Hex()); ok {
		t.Fatal("ERC-721-style log was treated as an ERC-20 allowance")
	}

	stringType, err := abi.NewType("string", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	reason, err := (abi.Arguments{{Type: stringType}}).Pack("limit reached")
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(hexutil.Encode(append(common.FromHex("0x08c379a0"), reason...)))
	if got := revertReason(payload); got != "limit reached" {
		t.Fatalf("unexpected revert reason: %q", got)
	}
}

func TestGnoMessagesAndSource(t *testing.T) {
	raw := `{"hash":"qM2kUaOMFz0Y6fw6GkPIy3zgasJw3kx0Ug8Hw0YMq18=","success":false,"block_height":10,
	  "gas_fee":{"amount":5000,"denom":"ugnot"},"response":{"error":"execution failed"},
	  "messages":[
	    {"value":{"__typename":"BankMsgSend","from_address":"alice","to_address":"bob","amount":"37ugnot"}},
	    {"value":{"__typename":"MsgCall","caller":"alice","pkg_path":"gno.land/r/test/demo","func":"Ping"}},
	    {"value":{"__typename":"MsgRun","caller":"alice","send":""}},
	    {"value":{"__typename":"MsgAddPackage","creator":"alice","package":{"path":"gno.land/r/test/demo"}}}]}`
	var tx gnoTx
	if err := json.Unmarshal([]byte(raw), &tx); err != nil {
		t.Fatal(err)
	}
	out := tx.activity()
	if out.Status != "failed" || out.Failure != "execution failed" || out.Fee != "5000" || len(out.Operations) != 4 {
		t.Fatalf("Gno activity not decoded: %+v", out)
	}
	if out.Operations[0].Amount != "37" || out.Operations[1].Method != "Ping" || out.Operations[3].Kind != "deployment" {
		t.Fatalf("unexpected Gno operations: %+v", out.Operations)
	}
	findings := analyzeSource("example.gno", []byte("package example\nfunc F() { panic(\"failed\") }"))
	if len(findings) != 1 || !strings.Contains(findings[0], "Line 2") {
		t.Fatalf("unexpected source findings: %v", findings)
	}
}

func TestDetectionsAndDormancyEvidence(t *testing.T) {
	now := time.Now().UTC()
	cutoff := now.Add(-30 * 24 * time.Hour)
	permission := data.Permission{ApprovedAt: cutoff.Add(-time.Hour), Unlimited: true}
	coverage := historyCoverage{indexed: true, tokenStart: cutoff.Add(-time.Minute)}
	if !dormantPermission(permission, coverage, cutoff, false) ||
		dormantPermission(permission, coverage, cutoff, true) ||
		dormantPermission(permission, historyCoverage{indexed: true, tokenStart: now}, cutoff, false) {
		t.Fatalf("dormancy did not respect observation coverage")
	}
	permission.Dormant = true
	state := data.State{
		Updated: now, BalanceReady: true, Wallet: data.Wallet{ID: 7, Address: "alice", Low: "10", Large: "12"},
		Assets:      []data.Asset{{Symbol: "ETH", Amount: "9"}},
		Permissions: []data.Permission{permission},
		Activity: []data.Activity{
			{Transaction: chain.Transaction{Hash: "one", From: "alice", Status: "failed"}, Failure: "reverted"},
			{Transaction: chain.Transaction{Hash: "two", From: "alice", Status: "success"}, Unverified: true, Contract: "unknown",
				Operations: []data.Operation{
					{Kind: "transfer", From: "alice", To: "bob", Amount: "13", Denom: "native"},
					{Kind: "transfer", From: "bob", To: "alice", Amount: "50", Denom: "native"},
				}},
		},
	}
	found := []string{}
	for _, incident := range detect(state) {
		found = append(found, incident.Rule)
	}
	slices.Sort(found)
	want := []string{"dormant_permission", "failed_execution", "large_transfer", "low_balance", "unlimited_allowance", "unverified_contract"}
	if !slices.Equal(found, want) {
		t.Fatalf("got %v, want %v", found, want)
	}
}

func TestPolygonConfiguredIndexerHistory(t *testing.T) {
	owner := "0x0000000000000000000000000000000000000001"
	token := "0x0000000000000000000000000000000000000002"
	spender := common.HexToAddress("0x03")
	payload, err := erc20.Pack("approve", spender, maxAllowance)
	if err != nil {
		t.Fatal(err)
	}
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("apikey") != "fixture-key" {
			http.Error(w, "bad key", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/137/api/v2/addresses/" + owner + "/transactions":
			fmt.Fprintf(w, `{"items":[{"hash":"0x01","from":{"hash":%q},"to":{"hash":%q,"is_contract":true,"is_verified":false},
			  "block_number":1,"timestamp":"2026-01-01T00:00:00Z","status":"ok","value":"0","raw_input":%q,
			  "fee":{"value":"10"}}]}`, owner, token, hexutil.Encode(payload))
		case "/137/api/v2/addresses/" + owner + "/token-transfers":
			fmt.Fprint(w, `{"items":[],"next_page_params":null}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fixture.Close)
	source := evmSource{network: "polygon", indexer: fixture.URL + "/137", apiKey: "fixture-key", http: fixture.Client()}
	items, coverage, err := source.history(t.Context(), owner)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Network != "polygon" || items[0].Fee != "10" || !items[0].Unverified ||
		len(items[0].Operations) != 1 || items[0].Operations[0].Spender != spender.Hex() ||
		!coverage.indexed || coverage.tokenStart.IsZero() {
		t.Fatalf("unexpected Polygon history: %+v, %+v", items, coverage)
	}
}
