package engine

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Saurabh-1785/chainlens/backend/internal/chain"
	"github.com/Saurabh-1785/chainlens/backend/internal/data"
	"github.com/gnolang/gno/tm2/pkg/std"
)

type gnoSource struct {
	adapter *chain.Gno
	indexer string
	http    *http.Client
}

func (g gnoSource) query(ctx context.Context, query string, variables map[string]string, dest any) error {
	if g.indexer == "" {
		return errors.New("Gno indexer unavailable")
	}
	var envelope struct {
		Data   json.RawMessage
		Errors []struct{ Message string }
	}
	body := map[string]any{"query": query, "variables": variables}
	if err := providerJSON(ctx, g.http, http.MethodPost, g.indexer, body, nil, &envelope); err != nil {
		return err
	}
	for _, failure := range envelope.Errors {
		if failure.Message != "item not found in storage" {
			return fmt.Errorf("Gno indexer: %s", failure.Message)
		}
	}
	if len(envelope.Data) == 0 || string(envelope.Data) == "null" {
		return chain.ErrNotFound
	}
	return json.Unmarshal(envelope.Data, dest)
}

type gnoTx struct {
	Hash    string
	Success bool
	Height  uint64 `json:"block_height"`
	GasUsed uint64 `json:"gas_used"`
	GasFee  struct {
		Amount json.Number
		Denom  string
	} `json:"gas_fee"`
	Response struct{ Error, Log, Info string }
	Messages []struct {
		Value struct {
			Type    string `json:"__typename"`
			From    string `json:"from_address"`
			To      string `json:"to_address"`
			Caller  string
			Creator string
			Realm   string `json:"pkg_path"`
			Func    string
			Amount  string
			Send    string
			Package struct{ Path string }
		}
	}
}

const gnoTxFields = `{hash success block_height gas_used gas_fee{amount denom} response{error log info}
	messages{value{__typename
		... on BankMsgSend{from_address to_address amount}
		... on MsgCall{caller pkg_path func send}
		... on MsgAddPackage{creator package{path} send}
		... on MsgRun{caller send}
	}}}`

func (raw gnoTx) activity() data.Activity {
	hash, _ := base64.StdEncoding.DecodeString(raw.Hash)
	if len(hash) != 32 {
		return data.Activity{}
	}
	status, failure := "success", ""
	if !raw.Success {
		status = "failed"
		failure = firstText(raw.Response.Error, raw.Response.Log, raw.Response.Info)
	}
	tx := data.Activity{
		Network: "gno", Failure: failure, Operations: []data.Operation{},
		Transaction: chain.Transaction{Hash: hex.EncodeToString(hash), BlockHeight: &raw.Height, GasUsed: &raw.GasUsed, Status: status},
	}
	if raw.GasFee.Denom == "ugnot" {
		tx.Fee = raw.GasFee.Amount.String()
	}
	for _, message := range raw.Messages {
		m := message.Value
		op := data.Operation{Method: m.Func, From: m.Caller, Contract: m.Realm}
		amount := m.Send
		switch m.Type {
		case "BankMsgSend":
			op.Kind, op.From, op.To, amount = "transfer", m.From, m.To, m.Amount
		case "MsgCall":
			op.Kind = "contract_call"
			tx.Contract = m.Realm
		case "MsgAddPackage":
			op.Kind, op.From, op.Contract = "deployment", m.Creator, m.Package.Path
		case "MsgRun":
			op.Kind, op.Method = "contract_call", "run"
		default:
			op.Kind, op.Method = "unknown", m.Type
		}
		if op.From != "" && tx.From == "" {
			tx.From = op.From
		}
		if op.To != "" && tx.To == "" {
			tx.To = op.To
		}
		coins, _ := std.ParseCoins(amount)
		if len(coins) == 0 {
			tx.Operations = append(tx.Operations, op)
		}
		for _, coin := range coins {
			op.Amount, op.Denom = strconv.FormatInt(coin.Amount, 10), coin.Denom
			tx.Operations = append(tx.Operations, op)
		}
	}
	return tx
}

func (g gnoSource) history(ctx context.Context, address string) ([]data.Activity, error) {
	var query strings.Builder
	query.WriteString("query($a:String!){")
	for _, filter := range []struct{ name, route, message, field string }{
		{"incoming", "send", "BankMsgSend", "to_address"}, {"outgoing", "send", "BankMsgSend", "from_address"},
		{"calls", "exec", "MsgCall", "caller"}, {"packages", "add_package", "MsgAddPackage", "creator"},
		{"runs", "run", "MsgRun", "caller"},
	} {
		fmt.Fprintf(&query, `%s:getTransactions(where:{messages:{typeUrl:{eq:%q},value:{%s:{%s:{eq:$a}}}}},order:{heightAndIndex:DESC},limit:20)%s `,
			filter.name, filter.route, filter.message, filter.field, gnoTxFields)
	}
	query.WriteString("}")
	var matches map[string][]gnoTx
	if err := g.query(ctx, query.String(), map[string]string{"a": address}, &matches); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	result := []data.Activity{}
	for _, items := range matches {
		for _, item := range items {
			tx := item.activity()
			if tx.Hash == "" || seen[tx.Hash] {
				continue
			}
			for _, op := range tx.Operations {
				if op.From == address || op.To == address {
					seen[tx.Hash] = true
					result = append(result, tx)
					break
				}
			}
		}
	}
	if err := g.addBlockTimes(ctx, result); err != nil {
		return result, err
	}
	return result, nil
}

func (g gnoSource) inspect(ctx context.Context, hash string) (data.Activity, error) {
	raw, err := chain.GnoHash(hash)
	if err != nil {
		return data.Activity{}, err
	}
	hash = hex.EncodeToString(raw)
	var response struct {
		Transactions []gnoTx `json:"getTransactions"`
	}
	query := "query($hash:String!){getTransactions(where:{hash:{eq:$hash}},limit:1)" + gnoTxFields + "}"
	if err := g.query(ctx, query, map[string]string{"hash": base64.StdEncoding.EncodeToString(raw)}, &response); err != nil {
		return data.Activity{}, err
	}
	if len(response.Transactions) == 0 {
		return data.Activity{}, chain.ErrNotFound
	}
	results := []data.Activity{response.Transactions[0].activity()}
	if results[0].Hash != hash {
		return data.Activity{}, errors.New("Gno indexer returned a different transaction")
	}
	if err := g.addBlockTimes(ctx, results); err != nil {
		return data.Activity{}, err
	}
	return results[0], nil
}

func (g gnoSource) addBlockTimes(ctx context.Context, items []data.Activity) error {
	if len(items) == 0 {
		return nil
	}
	var query strings.Builder
	query.WriteString("{")
	seen := map[uint64]bool{}
	for _, tx := range items {
		height := *tx.BlockHeight
		if !seen[height] {
			seen[height] = true
			fmt.Fprintf(&query, "b%d:getBlocks(where:{height:{eq:%d}},limit:1){time} ", height, height)
		}
	}
	query.WriteString("}")
	var stamps map[string][]struct{ Time time.Time }
	if err := g.query(ctx, query.String(), nil, &stamps); err != nil {
		return err
	}
	for i := range items {
		if rows := stamps["b"+strconv.FormatUint(*items[i].BlockHeight, 10)]; len(rows) > 0 {
			items[i].Time = rows[0].Time
		}
	}
	return nil
}

var realmPath = regexp.MustCompile(`^gno\.land/r/[a-z0-9_]+(/[a-z0-9_]+)+$`)
var gnoFile = regexp.MustCompile(`^[a-zA-Z0-9_]+\.gno$`)

type SourceFile struct {
	Name     string   `json:"name"`
	Source   string   `json:"source"`
	Findings []string `json:"findings"`
}

func (g gnoSource) source(ctx context.Context, path string) ([]SourceFile, error) {
	if len(path) > 180 || !realmPath.MatchString(path) {
		return nil, chain.ErrInvalidInput
	}
	names, err := g.adapter.Query(ctx, "vm/qfile", []byte(path))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not found") || strings.Contains(strings.ToLower(err.Error()), "unknown package") {
			return nil, chain.ErrNotFound
		}
		return nil, err
	}
	files := []SourceFile{}
	for _, name := range strings.Fields(string(names)) {
		if !gnoFile.MatchString(name) || strings.HasSuffix(name, "_test.gno") {
			continue
		}
		if len(files) == 12 {
			break
		}
		raw, err := g.adapter.Query(ctx, "vm/qfile", []byte(path+"/"+name))
		if err != nil {
			return nil, err
		}
		if len(raw) > 128<<10 {
			files = append(files, SourceFile{Name: name, Findings: []string{"File exceeds the 128 KiB analysis limit."}})
			continue
		}
		files = append(files, SourceFile{Name: name, Source: string(raw), Findings: analyzeSource(name, raw)})
	}
	if len(files) == 0 {
		return nil, chain.ErrNotFound
	}
	return files, nil
}

func analyzeSource(name string, source []byte) []string {
	findings := []string{}
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, name, source, parser.SkipObjectResolution)
	if err != nil {
		return []string{"This file uses syntax the source analyzer could not parse."}
	}
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || len(findings) >= 40 {
			return true
		}
		line := set.Position(call.Pos()).Line
		switch fn := call.Fun.(type) {
		case *ast.Ident:
			if fn.Name == "panic" {
				findings = append(findings, fmt.Sprintf("Line %d uses panic, which can abort realm execution.", line))
			}
		case *ast.SelectorExpr:
			if fn.Sel.Name == "SendCoins" {
				findings = append(findings, fmt.Sprintf("Line %d sends coins. Review the caller and amount checks.", line))
			}
		}
		return true
	})
	return findings
}

func firstText(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			runes := []rune(value)
			return string(runes[:min(len(runes), 1000)])
		}
	}
	return ""
}
