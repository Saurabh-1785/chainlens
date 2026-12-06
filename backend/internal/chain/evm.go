package chain

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
)

type EVM struct {
	rpc      *ethclient.Client
	currency string
}

func DialEVM(ctx context.Context, endpoint, currency string) (*EVM, error) {
	client, err := ethclient.DialContext(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	return &EVM{rpc: client, currency: currency}, nil
}

func (e *EVM) Close() {
	e.rpc.Close()
}

func (e *EVM) GetBalance(ctx context.Context, address string) (Balance, error) {
	if !common.IsHexAddress(address) {
		return Balance{}, fmt.Errorf("%w: expected a 20-byte EVM address", ErrInvalidInput)
	}
	account := common.HexToAddress(address)
	amount, err := e.rpc.BalanceAt(ctx, account, nil)
	if err != nil {
		return Balance{}, err
	}
	return Balance{Address: account.Hex(), Amount: amount.String(), Currency: e.currency, Decimals: 18}, nil
}

func (e *EVM) GetLatestHeight(ctx context.Context) (uint64, error) {
	return e.rpc.BlockNumber(ctx)
}

func (e *EVM) GetBlock(ctx context.Context, height uint64) (Block, error) {
	// Ask only for hashes so Polygon-specific transaction types need no decoding.
	var result *struct {
		Hash         common.Hash     `json:"hash"`
		Timestamp    *hexutil.Uint64 `json:"timestamp"`
		Transactions []common.Hash   `json:"transactions"`
	}
	if err := e.rpc.Client().CallContext(ctx, &result, "eth_getBlockByNumber", fmt.Sprintf("0x%x", height), false); err != nil {
		return Block{}, err
	}
	if result == nil {
		return Block{}, ErrNotFound
	}
	if result.Timestamp == nil || *result.Timestamp > math.MaxInt64 || result.Hash == (common.Hash{}) || result.Transactions == nil {
		return Block{}, fmt.Errorf("invalid EVM block result")
	}
	return Block{
		Height:           height,
		Hash:             result.Hash.Hex(),
		Time:             time.Unix(int64(*result.Timestamp), 0).UTC(),
		TransactionCount: uint64(len(result.Transactions)),
	}, nil
}

func (e *EVM) GetTransaction(ctx context.Context, input string) (Transaction, error) {
	bytes, err := hex.DecodeString(strings.TrimPrefix(strings.ToLower(input), "0x"))
	if err != nil || len(bytes) != common.HashLength {
		return Transaction{}, fmt.Errorf("%w: expected a 32-byte hexadecimal transaction hash", ErrInvalidInput)
	}
	hash := common.BytesToHash(bytes)
	tx, pending, err := e.rpc.TransactionByHash(ctx, hash)
	if errors.Is(err, ethereum.NotFound) {
		return Transaction{}, ErrNotFound
	}
	if err != nil {
		return Transaction{}, err
	}

	from, err := types.Sender(types.LatestSignerForChainID(tx.ChainId()), tx)
	if err != nil {
		return Transaction{}, fmt.Errorf("recover EVM sender: %w", err)
	}
	result := Transaction{Hash: hash.Hex(), From: from.Hex(), Value: tx.Value().String(), Status: "pending"}
	if to := tx.To(); to != nil {
		result.To = to.Hex()
	}
	if pending {
		return result, nil
	}

	receipt, err := e.rpc.TransactionReceipt(ctx, hash)
	if err != nil {
		return Transaction{}, err
	}
	if receipt.BlockNumber == nil || !receipt.BlockNumber.IsUint64() {
		return Transaction{}, fmt.Errorf("invalid EVM receipt block number")
	}
	height := receipt.BlockNumber.Uint64()
	result.BlockHeight = &height
	result.GasUsed = &receipt.GasUsed
	switch {
	case len(receipt.PostState) > 0:
		result.Status = "confirmed"
	case receipt.Status == types.ReceiptStatusSuccessful:
		result.Status = "success"
	default:
		result.Status = "failed"
	}
	return result, nil
}
