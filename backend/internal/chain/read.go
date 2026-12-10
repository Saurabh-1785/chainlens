package chain

import (
	"context"
	"fmt"

	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/gnolang/gno/tm2/pkg/amino"
	tmclient "github.com/gnolang/gno/tm2/pkg/bft/rpc/client"
	"github.com/gnolang/gno/tm2/pkg/std"
)

func (e *EVM) Client() *ethclient.Client { return e.rpc }

func (g *Gno) Coins(ctx context.Context, address string) (std.Coins, error) {
	bytes, err := g.Query(ctx, "bank/balances/"+address, nil)
	if err != nil || len(bytes) == 0 {
		return nil, err
	}
	var coins std.Coins
	err = amino.UnmarshalJSON(bytes, &coins)
	return coins, err
}

func (g *Gno) Query(ctx context.Context, path string, data []byte) ([]byte, error) {
	result, err := g.rpc.ABCIQuery(ctx, path, data)
	if err != nil {
		return nil, err
	}
	if result.Response.Error != nil {
		return nil, fmt.Errorf("Gno query: %v", result.Response.Error)
	}
	return result.Response.Data, nil
}

func (g *Gno) RPC() *tmclient.RPCClient { return g.rpc }
