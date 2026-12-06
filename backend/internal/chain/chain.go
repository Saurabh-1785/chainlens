package chain

import (
	"context"
	"errors"
	"time"
)

var (
	ErrInvalidInput = errors.New("invalid input")
	ErrNotFound     = errors.New("not found")
)

type ChainAdapter interface {
	GetBalance(ctx context.Context, address string) (Balance, error)
	GetTransaction(ctx context.Context, hash string) (Transaction, error)
	GetBlock(ctx context.Context, height uint64) (Block, error)
	GetLatestHeight(ctx context.Context) (uint64, error)
}

type Network struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	ChainID  string       `json:"chain_id"`
	Currency string       `json:"currency"`
	Testnet  bool         `json:"testnet"`
	Adapter  ChainAdapter `json:"-"`
}

// Amounts are exact integers expressed in the network's smallest native unit.
type Balance struct {
	Address  string `json:"address"`
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
	Decimals int    `json:"decimals"`
}

type Block struct {
	Height           uint64    `json:"height"`
	Hash             string    `json:"hash"`
	Time             time.Time `json:"time"`
	TransactionCount uint64    `json:"transaction_count"`
}

type Transaction struct {
	Hash        string  `json:"hash"`
	BlockHeight *uint64 `json:"block_height"`
	Status      string  `json:"status"`
	GasUsed     *uint64 `json:"gas_used,omitempty"`
	From        string  `json:"from,omitempty"`
	To          string  `json:"to,omitempty"`
	Value       string  `json:"value,omitempty"`
}
