package chain

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gnolang/gno/tm2/pkg/amino"
	tmclient "github.com/gnolang/gno/tm2/pkg/bft/rpc/client"
	rpctypes "github.com/gnolang/gno/tm2/pkg/bft/rpc/lib/types"
	"github.com/gnolang/gno/tm2/pkg/crypto"
	"github.com/gnolang/gno/tm2/pkg/std"
)

type Gno struct {
	rpc        *tmclient.RPCClient
	indexerURL string
	http       *http.Client
}

func DialGno(endpoint, indexerURL string, timeout time.Duration) (*Gno, error) {
	client, err := tmclient.NewHTTPClient(endpoint, tmclient.WithRequestTimeout(timeout))
	if err != nil {
		return nil, err
	}
	return &Gno{rpc: client, indexerURL: indexerURL, http: &http.Client{Timeout: timeout}}, nil
}

func (g *Gno) Close() error {
	g.http.CloseIdleConnections()
	return g.rpc.Close()
}

func (g *Gno) GetBalance(ctx context.Context, input string) (Balance, error) {
	address, err := crypto.AddressFromBech32(input)
	if err != nil {
		return Balance{}, fmt.Errorf("%w: expected a Gno bech32 address", ErrInvalidInput)
	}
	canonical := crypto.AddressToBech32(address)
	query, err := g.rpc.ABCIQuery(ctx, "bank/balances/"+canonical, nil)
	if err != nil {
		return Balance{}, err
	}
	if query.Response.Error != nil {
		return Balance{}, fmt.Errorf("Gno balance query failed: %v", query.Response.Error)
	}
	var coins std.Coins
	if len(query.Response.Data) != 0 {
		if err := amino.UnmarshalJSON(query.Response.Data, &coins); err != nil {
			return Balance{}, fmt.Errorf("decode Gno balance: %w", err)
		}
	}
	return Balance{
		Address: canonical, Amount: strconv.FormatInt(coins.AmountOf("ugnot"), 10),
		Currency: "GNOT", Decimals: 6,
	}, nil
}

func (g *Gno) GetLatestHeight(ctx context.Context) (uint64, error) {
	status, err := g.rpc.Status(ctx, nil)
	if err != nil {
		return 0, err
	}
	height := status.SyncInfo.LatestBlockHeight
	if height < 0 {
		return 0, fmt.Errorf("invalid Gno latest height")
	}
	return uint64(height), nil
}

func (g *Gno) GetBlock(ctx context.Context, height uint64) (Block, error) {
	if height == 0 || height > math.MaxInt64 {
		return Block{}, fmt.Errorf("%w: Gno block height must be between 1 and %d", ErrInvalidInput, int64(math.MaxInt64))
	}
	number := int64(height)
	result, err := g.rpc.Block(ctx, &number)
	if err != nil {
		if gnoRPCError(err, "height must be less than or equal to", "block meta not found", "block not found") {
			return Block{}, ErrNotFound
		}
		return Block{}, err
	}
	if result.Block == nil || result.BlockMeta == nil {
		return Block{}, fmt.Errorf("incomplete Gno block result")
	}
	return Block{
		Height:           height,
		Hash:             hex.EncodeToString(result.BlockMeta.BlockID.Hash),
		Time:             result.Block.Time.UTC(),
		TransactionCount: uint64(len(result.Block.Txs)),
	}, nil
}

func (g *Gno) GetTransaction(ctx context.Context, input string) (Transaction, error) {
	hash, err := GnoHash(input)
	if err != nil {
		return Transaction{}, err
	}
	if g.indexerURL != "" {
		return g.indexedTransaction(ctx, hash)
	}

	result, err := g.rpc.Tx(ctx, hash)
	if err != nil {
		if gnoRPCError(err, "could not find tx result") {
			return Transaction{}, ErrNotFound
		}
		return Transaction{}, err
	}
	if result.Height < 0 || result.TxResult.GasUsed < 0 {
		return Transaction{}, fmt.Errorf("invalid Gno transaction result")
	}
	return gnoTransaction(hash, uint64(result.Height), uint64(result.TxResult.GasUsed), result.TxResult.Error == nil), nil
}

func GnoHash(input string) ([]byte, error) {
	hash, err := hex.DecodeString(strings.TrimPrefix(strings.ToLower(input), "0x"))
	if err != nil || len(hash) != 32 {
		hash, err = base64.StdEncoding.Strict().DecodeString(input)
	}
	if err != nil || len(hash) != 32 {
		return nil, fmt.Errorf("%w: expected a 32-byte hexadecimal or base64 Gno transaction hash", ErrInvalidInput)
	}
	return hash, nil
}

func (g *Gno) indexedTransaction(ctx context.Context, hash []byte) (Transaction, error) {
	encoded := base64.StdEncoding.EncodeToString(hash)
	body, err := json.Marshal(struct {
		Query     string            `json:"query"`
		Variables map[string]string `json:"variables"`
	}{
		Query: `query($hash: String!) {
			getTransactions(where: {hash: {eq: $hash}}, limit: 1) {
				hash block_height gas_used success
			}
		}`,
		Variables: map[string]string{"hash": encoded},
	})
	if err != nil {
		return Transaction{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.indexerURL, bytes.NewReader(body))
	if err != nil {
		return Transaction{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := g.http.Do(req)
	if err != nil {
		return Transaction{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return Transaction{}, fmt.Errorf("Gno indexer returned HTTP %d", res.StatusCode)
	}
	var response struct {
		Data *struct {
			Transactions []struct {
				Hash    string `json:"hash"`
				Height  uint64 `json:"block_height"`
				GasUsed uint64 `json:"gas_used"`
				Success bool   `json:"success"`
			} `json:"getTransactions"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&response); err != nil {
		return Transaction{}, fmt.Errorf("decode Gno indexer response: %w", err)
	}
	if len(response.Errors) != 0 {
		message := response.Errors[0].Message
		if len(response.Errors) == 1 && message == "item not found in storage" {
			return Transaction{}, ErrNotFound
		}
		return Transaction{}, fmt.Errorf("Gno indexer query: %s", message)
	}
	if response.Data == nil || response.Data.Transactions == nil {
		return Transaction{}, fmt.Errorf("missing Gno indexer transaction data")
	}
	if len(response.Data.Transactions) == 0 {
		return Transaction{}, ErrNotFound
	}
	tx := response.Data.Transactions[0]
	if tx.Hash != encoded {
		return Transaction{}, fmt.Errorf("Gno indexer returned a different transaction hash")
	}
	return gnoTransaction(hash, tx.Height, tx.GasUsed, tx.Success), nil
}

func gnoTransaction(hash []byte, height, gasUsed uint64, success bool) Transaction {
	status := "failed"
	if success {
		status = "success"
	}
	return Transaction{Hash: hex.EncodeToString(hash), BlockHeight: &height, GasUsed: &gasUsed, Status: status}
}

func gnoRPCError(err error, phrases ...string) bool {
	var rpcError *rpctypes.RPCError
	if !errors.As(err, &rpcError) {
		return false
	}
	message := strings.ToLower(rpcError.Message + " " + rpcError.Data)
	for _, phrase := range phrases {
		if strings.Contains(message, phrase) {
			return true
		}
	}
	return false
}
