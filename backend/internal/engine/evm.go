package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Saurabh-1785/chainlens/backend/internal/chain"
	"github.com/Saurabh-1785/chainlens/backend/internal/data"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/rpc"
	"golang.org/x/sync/errgroup"
)

type supportedToken struct{ address, symbol, price string }

var supportedTokens = map[string][]supportedToken{
	"ethereum": {
		{"0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48", "USDC", "usd-coin"},
		{"0xdac17f958d2ee523a2206206994597c13d831ec7", "USDT", "tether"},
	},
	"polygon": {
		{"0x3c499c542cef5e3811e1192ce70d8cc03d5c3359", "USDC", "usd-coin"},
		{"0xc2132d05d31c914a87c6611c10748aeb04b58e8f", "USDT", "tether"},
	},
}

var erc20 = mustABI(`[
{"type":"function","name":"transfer","inputs":[{"type":"address"},{"type":"uint256"}]},
{"type":"function","name":"transferFrom","inputs":[{"type":"address"},{"type":"address"},{"type":"uint256"}]},
{"type":"function","name":"approve","inputs":[{"type":"address"},{"type":"uint256"}]},
{"type":"function","name":"balanceOf","inputs":[{"type":"address"}],"outputs":[{"type":"uint256"}]},
{"type":"function","name":"allowance","inputs":[{"type":"address"},{"type":"address"}],"outputs":[{"type":"uint256"}]}
]`)

func mustABI(raw string) abi.ABI {
	result, err := abi.JSON(strings.NewReader(raw))
	if err != nil {
		panic(err)
	}
	return result
}

var (
	approvalTopic = crypto.Keccak256Hash([]byte("Approval(address,address,uint256)"))
	transferTopic = crypto.Keccak256Hash([]byte("Transfer(address,address,uint256)"))
)

type evmSource struct {
	adapter *chain.EVM
	network string
	indexer string
	apiKey  string
	http    *http.Client
}

type addressInfo struct {
	Hash       string `json:"hash"`
	IsContract bool   `json:"is_contract"`
	IsVerified *bool  `json:"is_verified"`
}

type indexedEVM struct {
	Hash      string
	From      addressInfo
	To        addressInfo
	Created   addressInfo `json:"created_contract"`
	Value     string
	RawInput  string `json:"raw_input"`
	Method    string
	GasUsed   string `json:"gas_used"`
	Height    uint64 `json:"block_number"`
	Timestamp time.Time
	Status    string
	Result    string
	Fee       struct{ Value string }
	Reason    json.RawMessage `json:"revert_reason"`
}

type rpcEVM struct {
	Hash   common.Hash
	From   common.Address
	To     *common.Address
	Input  hexutil.Bytes
	Value  hexutil.Big
	Height *hexutil.Uint64 `json:"blockNumber"`
}

func decodeEVM(input []byte, from, to, value, method string, contract bool) []data.Operation {
	ops := []data.Operation{}
	if to == "" {
		return append(ops, data.Operation{Kind: "deployment", From: from, Amount: value, Denom: "native"})
	}
	if amount := integer(value); amount.Sign() > 0 || (len(input) == 0 && !contract) {
		ops = append(ops, data.Operation{Kind: "transfer", From: from, To: to, Amount: amount.String(), Denom: "native"})
	}
	if len(input) >= 4 && contract {
		if decoded, err := erc20.MethodById(input[:4]); err == nil {
			if args, err := decoded.Inputs.Unpack(input[4:]); err == nil {
				op := data.Operation{Method: decoded.RawName, Contract: to, From: from}
				switch decoded.RawName {
				case "transfer":
					op.Kind, op.To, op.Amount = "transfer", args[0].(common.Address).Hex(), args[1].(*big.Int).String()
					return append(ops, op)
				case "transferFrom":
					op.Kind, op.Spender = "transfer", from
					op.From, op.To, op.Amount = args[0].(common.Address).Hex(), args[1].(common.Address).Hex(), args[2].(*big.Int).String()
					return append(ops, op)
				case "approve":
					op.Kind, op.Spender, op.Amount = "approval", args[0].(common.Address).Hex(), args[1].(*big.Int).String()
					return append(ops, op)
				}
			}
		}
		if method == "" {
			method = hexutil.Encode(input[:4])
		}
	}
	if contract || (len(input) > 0 && len(ops) == 0) {
		kind := "contract_call"
		if !contract {
			kind = "data"
		}
		ops = append(ops, data.Operation{Kind: kind, Method: method, From: from, To: to})
	}
	return ops
}

func decodeLog(log *types.Log, sender string) (data.Operation, bool) {
	if len(log.Topics) != 3 || len(log.Data) != 32 || log.Removed {
		return data.Operation{}, false
	}
	op := data.Operation{
		Contract: log.Address.Hex(),
		From:     common.BytesToAddress(log.Topics[1].Bytes()).Hex(),
		Amount:   new(big.Int).SetBytes(log.Data).String(),
	}
	counterparty := common.BytesToAddress(log.Topics[2].Bytes()).Hex()
	switch log.Topics[0] {
	case approvalTopic:
		op.Kind, op.Method, op.Spender = "approval", "Approval", counterparty
	case transferTopic:
		op.Kind, op.Method, op.To, op.Spender = "transfer", "Transfer", counterparty, sender
	default:
		return data.Operation{}, false
	}
	return op, true
}

func revertReason(raw json.RawMessage) string {
	var value string
	if json.Unmarshal(raw, &value) == nil {
		if strings.HasPrefix(value, "0x") {
			if payload, err := hexutil.Decode(value); err == nil {
				if reason, err := abi.UnpackRevert(payload); err == nil {
					return firstText(reason)
				}
			}
		}
		return firstText(value)
	}
	var object struct{ Reason, Message, Raw string }
	if json.Unmarshal(raw, &object) == nil {
		if object.Raw != "" {
			encoded, _ := json.Marshal(object.Raw)
			return firstText(object.Reason, object.Message, revertReason(encoded))
		}
		return firstText(object.Reason, object.Message)
	}
	return ""
}

func (s evmSource) indexed(ctx context.Context, path string, dest any) error {
	if s.indexer == "" {
		return errors.New("EVM indexer unavailable")
	}
	endpoint := strings.TrimRight(s.indexer, "/") + "/api/v2/" + path
	if s.apiKey != "" {
		// Blockscout Pro documents the API key as a query parameter.
		endpoint += "?" + url.Values{"apikey": {s.apiKey}}.Encode()
	}
	return providerJSON(ctx, s.http, http.MethodGet, endpoint, nil, nil, dest)
}

type historyCoverage struct {
	indexed    bool
	tokenStart time.Time
}

func (s evmSource) history(ctx context.Context, address string) ([]data.Activity, historyCoverage, error) {
	var response struct {
		Items []indexedEVM
	}
	if err := s.indexed(ctx, "addresses/"+address+"/transactions", &response); err != nil || response.Items == nil {
		fallback, fallbackErr := s.recentRPC(ctx, address)
		return fallback, historyCoverage{}, fallbackErr
	}
	result := []data.Activity{}
	for _, item := range response.Items {
		if item.Height == 0 || item.Hash == "" {
			continue
		}
		height := item.Height
		status := "confirmed"
		var failure string
		switch strings.ToLower(item.Status) {
		case "ok", "success":
			status = "success"
		case "error", "failed":
			status, failure = "failed", firstText(revertReason(item.Reason), item.Result)
		}
		input, _ := hexutil.Decode(item.RawInput)
		tx := data.Activity{
			Network: s.network, Time: item.Timestamp, Fee: item.Fee.Value, Failure: failure,
			Transaction: chain.Transaction{Hash: strings.ToLower(item.Hash), BlockHeight: &height,
				Status: status, From: item.From.Hash, To: item.To.Hash, Value: item.Value},
			Operations: decodeEVM(input, item.From.Hash, item.To.Hash, item.Value, item.Method, item.To.IsContract),
		}
		if gas, ok := new(big.Int).SetString(item.GasUsed, 10); ok && gas.IsUint64() {
			used := gas.Uint64()
			tx.GasUsed = &used
		}
		if item.To.IsContract {
			tx.Contract = item.To.Hash
			tx.Unverified = item.To.IsVerified != nil && !*item.To.IsVerified
		}
		if item.Created.Hash != "" {
			tx.Contract = item.Created.Hash
			tx.Unverified = item.Created.IsVerified != nil && !*item.Created.IsVerified
		}
		result = append(result, tx)
	}
	// Token transfers supplement top-level transactions with owner-side events.
	coverage := historyCoverage{indexed: true}
	var tokenHistory struct {
		Next  json.RawMessage `json:"next_page_params"`
		Items []struct {
			Hash      string `json:"transaction_hash"`
			From      addressInfo
			To        addressInfo
			Height    uint64 `json:"block_number"`
			Timestamp time.Time
			Token     struct {
				Type    string
				Address string `json:"address_hash"`
			}
			Total struct{ Value string }
		}
	}
	if s.indexed(ctx, "addresses/"+address+"/token-transfers", &tokenHistory) == nil && tokenHistory.Items != nil {
		if string(tokenHistory.Next) == "null" {
			coverage.tokenStart = time.Unix(0, 0)
		} else {
			for _, item := range tokenHistory.Items {
				if !item.Timestamp.IsZero() && (coverage.tokenStart.IsZero() || item.Timestamp.Before(coverage.tokenStart)) {
					coverage.tokenStart = item.Timestamp
				}
			}
		}
		positions := make(map[string]int, len(result))
		for i, tx := range result {
			positions[tx.Hash] = i
		}
		for _, item := range tokenHistory.Items {
			if item.Token.Type != "ERC-20" || item.Hash == "" || item.Height == 0 || item.Total.Value == "" {
				continue
			}
			hash := strings.ToLower(item.Hash)
			op := data.Operation{Kind: "transfer", Method: "Transfer", Contract: item.Token.Address,
				From: item.From.Hash, To: item.To.Hash, Amount: item.Total.Value}
			if i, ok := positions[hash]; ok {
				result[i].Operations = append(result[i].Operations, op)
				continue
			}
			height := item.Height
			positions[hash] = len(result)
			result = append(result, data.Activity{Network: s.network, Time: item.Timestamp, Operations: []data.Operation{op},
				Transaction: chain.Transaction{Hash: hash, BlockHeight: &height, Status: "success"}})
		}
	}
	return result, coverage, nil
}

func (s evmSource) inspect(ctx context.Context, rawHash string) (data.Activity, error) {
	decoded, err := hexutil.Decode("0x" + strings.TrimPrefix(strings.ToLower(rawHash), "0x"))
	if err != nil || len(decoded) != common.HashLength {
		return data.Activity{}, chain.ErrInvalidInput
	}
	hash := common.BytesToHash(decoded)
	var raw *rpcEVM
	if err := s.adapter.Client().Client().CallContext(ctx, &raw, "eth_getTransactionByHash", hash); err != nil {
		return data.Activity{}, err
	}
	if raw == nil {
		return data.Activity{}, chain.ErrNotFound
	}
	return s.enrich(ctx, *raw, time.Time{}, true)
}

func (s evmSource) enrich(ctx context.Context, raw rpcEVM, stamp time.Time, detail bool) (data.Activity, error) {
	client := s.adapter.Client()
	from, to := raw.From.Hex(), ""
	isContract := false
	if raw.To != nil {
		to = raw.To.Hex()
		if detail {
			code, err := client.CodeAt(ctx, *raw.To, nil)
			isContract = len(code) > 0 || (err != nil && len(raw.Input) >= 4)
		} else {
			isContract = len(raw.Input) >= 4
		}
	}
	hash := raw.Hash.Hex()
	tx := data.Activity{Network: s.network, Time: stamp,
		Transaction: chain.Transaction{Hash: hash, Status: "pending", From: from, To: to, Value: raw.Value.ToInt().String()},
		Operations:  decodeEVM(raw.Input, from, to, raw.Value.ToInt().String(), "", isContract)}
	if isContract {
		tx.Contract = to
	}
	if raw.Height == nil {
		return tx, nil
	}
	receipt, err := client.TransactionReceipt(ctx, raw.Hash)
	if err != nil {
		return data.Activity{}, err
	}
	height := uint64(*raw.Height)
	if receipt.BlockNumber == nil || receipt.BlockNumber.Uint64() != height || receipt.TxHash != raw.Hash {
		return data.Activity{}, errors.New("receipt does not match transaction")
	}
	tx.BlockHeight, tx.GasUsed = &height, &receipt.GasUsed
	tx.Status = "success"
	if len(receipt.PostState) > 0 {
		tx.Status = "confirmed"
	} else if receipt.Status == types.ReceiptStatusFailed {
		tx.Status = "failed"
	}
	if receipt.EffectiveGasPrice != nil {
		tx.Fee = new(big.Int).Mul(receipt.EffectiveGasPrice, new(big.Int).SetUint64(receipt.GasUsed)).String()
	}
	if receipt.ContractAddress != (common.Address{}) {
		tx.Contract = receipt.ContractAddress.Hex()
	}
	for _, log := range receipt.Logs {
		if op, ok := decodeLog(log, from); ok {
			tx.Operations = append(tx.Operations, op)
		}
	}
	if detail && tx.Time.IsZero() {
		if block, err := s.adapter.GetBlock(ctx, height); err == nil {
			tx.Time = block.Time
		}
	}
	if detail && tx.Status == "failed" {
		var indexed indexedEVM
		if s.indexed(ctx, "transactions/"+hash, &indexed) == nil {
			tx.Failure = firstText(revertReason(indexed.Reason), indexed.Result)
			tx.Unverified = indexed.To.IsContract && indexed.To.IsVerified != nil && !*indexed.To.IsVerified
		}
	}
	return tx, nil
}

func (s evmSource) recentRPC(ctx context.Context, wallet string) ([]data.Activity, error) {
	client := s.adapter.Client()
	height, err := client.BlockNumber(ctx)
	if err != nil {
		return nil, err
	}
	// Confirmed recent blocks give keyless installations a bounded fallback.
	end := height - min(height, 2)
	start := end - min(end, 15)
	var blocks [16]*struct {
		Timestamp hexutil.Uint64
		Txs       []rpcEVM `json:"transactions"`
	}
	calls := make([]rpc.BatchElem, 0, len(blocks))
	for h := start; h <= end; h++ {
		calls = append(calls, rpc.BatchElem{Method: "eth_getBlockByNumber", Args: []any{hexutil.EncodeUint64(h), true}, Result: &blocks[h-start]})
	}
	for i := 0; i < len(calls); i += 4 {
		if err := client.Client().BatchCallContext(ctx, calls[i:min(i+4, len(calls))]); err != nil {
			return nil, err
		}
	}
	type hit struct {
		transaction rpcEVM
		stamp       time.Time
	}
	matches := []hit{}
	for i := len(calls) - 1; i >= 0; i-- {
		if calls[i].Error != nil || blocks[i] == nil {
			return nil, errors.New("provider did not return all fallback blocks")
		}
		block := blocks[i]
		for j := len(block.Txs) - 1; j >= 0 && len(matches) < 50; j-- {
			raw := block.Txs[j]
			if strings.EqualFold(raw.From.Hex(), wallet) || (raw.To != nil && strings.EqualFold(raw.To.Hex(), wallet)) {
				matches = append(matches, hit{raw, time.Unix(int64(block.Timestamp), 0).UTC()})
			}
		}
	}

	decoded := make([]data.Activity, len(matches))
	var receipts errgroup.Group
	receipts.SetLimit(6)
	for i, item := range matches {
		receipts.Go(func() error {
			tx, err := s.enrich(ctx, item.transaction, item.stamp, false)
			if err == nil {
				decoded[i] = tx
			}
			return err
		})
	}
	receiptErr := receipts.Wait()
	result := []data.Activity{}
	for _, tx := range decoded {
		if tx.Hash != "" {
			result = append(result, tx)
		}
	}
	return result, receiptErr
}

func (s evmSource) readToken(ctx context.Context, contract, method string, addresses ...string) (*big.Int, error) {
	args := make([]any, 0, len(addresses))
	for _, address := range addresses {
		args = append(args, common.HexToAddress(address))
	}
	call, err := erc20.Pack(method, args...)
	if err != nil {
		return nil, err
	}
	to := common.HexToAddress(contract)
	result, err := s.adapter.Client().CallContract(ctx, ethereum.CallMsg{To: &to, Data: call}, nil)
	if err != nil {
		return nil, err
	}
	values, err := erc20.Unpack(method, result)
	if err != nil || len(values) != 1 {
		return nil, fmt.Errorf("invalid %s response", method)
	}
	return values[0].(*big.Int), nil
}
