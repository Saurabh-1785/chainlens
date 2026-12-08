package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Saurabh-1785/chainlens/backend/internal/chain"
	"github.com/Saurabh-1785/chainlens/backend/internal/data"
	"github.com/Saurabh-1785/chainlens/backend/internal/store"
	"github.com/ethereum/go-ethereum/common"
	gnocrypto "github.com/gnolang/gno/tm2/pkg/crypto"
	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/errgroup"
)

type Options struct {
	GnoIndexer, EthereumIndexer, PolygonIndexer, BlockscoutKey string
	PriceURL, PriceKey                                         string
	Interval, Timeout, SnapshotInterval                        time.Duration
}

type Service struct {
	Store    *store.Store
	redis    *redis.Client
	networks map[string]chain.Network
	evm      map[string]evmSource
	gno      gnoSource
	http     *http.Client
	options  Options
	refresh  chan struct{}
}

func New(db *store.Store, cache *redis.Client, networks []chain.Network, options Options) *Service {
	httpClient := &http.Client{
		Timeout: options.Timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 4 || req.URL.Host != via[0].URL.Host || req.URL.Scheme != via[0].URL.Scheme {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	s := &Service{
		Store: db, redis: cache, options: options, http: httpClient, refresh: make(chan struct{}, 1),
		networks: map[string]chain.Network{}, evm: map[string]evmSource{},
	}
	for _, n := range networks {
		s.networks[n.ID] = n
		switch adapter := n.Adapter.(type) {
		case *chain.Gno:
			s.gno = gnoSource{adapter: adapter, indexer: options.GnoIndexer, http: httpClient}
		case *chain.EVM:
			indexer := options.EthereumIndexer
			if n.ID == "polygon" {
				indexer = options.PolygonIndexer
			}
			s.evm[n.ID] = evmSource{adapter: adapter, network: n.ID, indexer: indexer, apiKey: options.BlockscoutKey, http: httpClient}
		}
	}
	return s
}

func (s *Service) Ping(ctx context.Context) error {
	return s.redis.Ping(ctx).Err()
}

func ValidatePreferences(wallet *data.Wallet) error {
	wallet.Label = strings.TrimSpace(wallet.Label)
	if !utf8.ValidString(wallet.Label) || utf8.RuneCountInString(wallet.Label) > 60 || strings.ContainsRune(wallet.Label, 0) {
		return fmt.Errorf("%w: label must be at most 60 characters", chain.ErrInvalidInput)
	}
	for _, field := range []*string{&wallet.Low, &wallet.Large} {
		*field = strings.TrimSpace(*field)
		if *field == "" {
			continue
		}
		num, ok := new(big.Int).SetString(*field, 10)
		if !ok || num.Sign() < 0 || len(*field) > 78 || strings.HasPrefix(*field, "+") {
			return fmt.Errorf("%w: thresholds must be nonnegative integers in native base units", chain.ErrInvalidInput)
		}
		*field = num.String()
	}
	return nil
}

func (s *Service) NormalizeWallet(wallet *data.Wallet) error {
	if err := ValidatePreferences(wallet); err != nil {
		return err
	}
	n, ok := s.networks[wallet.Network]
	if !ok {
		return fmt.Errorf("%w: unknown network", chain.ErrInvalidInput)
	}
	wallet.ChainID = n.ChainID
	wallet.Address = strings.TrimSpace(wallet.Address)
	if n.ID == "gno" {
		address, err := gnocrypto.AddressFromBech32(wallet.Address)
		if err != nil {
			return fmt.Errorf("%w: expected a Gno bech32 address", chain.ErrInvalidInput)
		}
		wallet.Address = gnocrypto.AddressToBech32(address)
	} else {
		if !common.IsHexAddress(wallet.Address) {
			return fmt.Errorf("%w: expected a 20-byte EVM address", chain.ErrInvalidInput)
		}
		wallet.Address = common.HexToAddress(wallet.Address).Hex()
	}
	return nil
}

func (s *Service) Refresh() {
	select {
	case s.refresh <- struct{}{}:
	default:
	}
}

func (s *Service) RunIndexer(ctx context.Context) {
	ticker := time.NewTicker(s.options.Interval)
	defer ticker.Stop()
	s.Refresh()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.refresh:
		}
		if err := s.index(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("portfolio refresh failed", "error", err)
		}
	}
}

func (s *Service) index(ctx context.Context) error {
	states, err := s.Store.States(ctx)
	if err != nil || len(states) == 0 {
		return err
	}
	var workers errgroup.Group
	workers.SetLimit(3)
	for _, state := range states {
		workers.Go(func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if s.networks[state.Wallet.Network].ChainID != state.Wallet.ChainID {
				return nil
			}
			next := s.collect(ctx, state)
			save, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			return s.Store.SaveState(save, next)
		})
	}
	if err := workers.Wait(); err != nil {
		return err
	}
	snapshotCtx, cancel := context.WithTimeout(ctx, s.options.Timeout)
	defer cancel()
	sample, err := s.Portfolio(snapshotCtx)
	if err != nil || !sample.Complete || !slices.ContainsFunc(sample.Assets, func(asset data.Asset) bool {
		return !asset.Testnet
	}) {
		return err
	}
	at := time.Now().UTC().Truncate(s.options.SnapshotInterval)
	return s.Store.RecordSnapshot(snapshotCtx, data.Snapshot{Time: at, TotalUSD: sample.TotalUSD})
}

func (s *Service) collect(ctx context.Context, state data.State) data.State {
	ctx, cancel := context.WithTimeout(ctx, s.options.Timeout)
	defer cancel()
	wallet := state.Wallet
	n := s.networks[wallet.Network]
	next := data.State{Wallet: wallet, Updated: time.Now().UTC(), Issues: []string{}, Permissions: state.Permissions}
	var (
		assets   []data.Asset
		balErr   error
		history  []data.Activity
		histErr  error
		coverage historyCoverage
	)
	var requests errgroup.Group
	requests.Go(func() error {
		assets, balErr = s.balances(ctx, n, wallet.Address)
		return nil
	})
	requests.Go(func() error {
		if n.ID == "gno" {
			history, histErr = s.gno.history(ctx, wallet.Address)
			coverage.indexed = true
		} else {
			history, coverage, histErr = s.evm[n.ID].history(ctx, wallet.Address)
		}
		return nil
	})
	_ = requests.Wait()

	next.BalanceReady = balErr == nil
	next.Assets = assets
	if balErr != nil {
		next.Issues = append(next.Issues, "Some balances could not be refreshed.")
		present := map[string]bool{}
		for _, asset := range assets {
			present[asset.Contract] = true
		}
		for _, asset := range state.Assets {
			if !present[asset.Contract] {
				next.Assets = append(next.Assets, asset)
			}
		}
	}
	next.HistoryReady = histErr == nil
	if histErr != nil {
		next.Issues = append(next.Issues, "Transaction history could not be fully refreshed.")
	}
	if !coverage.indexed && n.ID != "gno" {
		next.Issues = append(next.Issues, "Indexed history unavailable. Showing observed activity from a recent block scan.")
	}
	next.Activity = history
	if n.ID != "gno" {
		var partial bool
		next.Permissions, partial = s.evm[n.ID].permissions(ctx, wallet.Address, state.Permissions, history, coverage)
		if partial {
			next.Issues = append(next.Issues, "Some token permission checks could not be completed.")
		}
	}
	return next
}

func (s *Service) balances(ctx context.Context, network chain.Network, address string) ([]data.Asset, error) {
	native := data.Asset{Network: network.ID, ChainID: network.ChainID, Symbol: network.Currency, Testnet: network.Testnet}
	assets := []data.Asset{}
	if network.ID == "gno" {
		coins, err := s.gno.adapter.Coins(ctx, address)
		if err != nil {
			return assets, err
		}
		native.Amount, native.Decimals = fmt.Sprint(coins.AmountOf("ugnot")), 6
		assets = append(assets, native)
		for _, coin := range coins {
			if coin.Denom == "ugnot" {
				continue
			}
			other := native
			other.Contract, other.Symbol, other.Amount, other.Decimals = coin.Denom, coin.Denom, fmt.Sprint(coin.Amount), 0
			assets = append(assets, other)
		}
		return assets, nil
	}

	balance, err := network.Adapter.GetBalance(ctx, address)
	if err == nil {
		native.Amount, native.Decimals = balance.Amount, balance.Decimals
		assets = append(assets, native)
	}
	for _, token := range supportedTokens[network.ID] {
		amount, tokenErr := s.evm[network.ID].readToken(ctx, token.address, "balanceOf", address)
		if tokenErr != nil {
			err = errors.Join(err, tokenErr)
			continue
		}
		asset := native
		asset.Contract, asset.Symbol, asset.Amount, asset.Decimals = token.address, token.symbol, amount.String(), 6
		assets = append(assets, asset)
	}
	return assets, err
}

func (s *Service) Inspect(ctx context.Context, network, hash string) (data.Activity, error) {
	ctx, cancel := context.WithTimeout(ctx, s.options.Timeout)
	defer cancel()
	if network == "gno" {
		return s.gno.inspect(ctx, hash)
	}
	if evm, ok := s.evm[network]; ok {
		return evm.inspect(ctx, hash)
	}
	return data.Activity{}, chain.ErrInvalidInput
}

func (s *Service) Source(ctx context.Context, path string) ([]SourceFile, error) {
	ctx, cancel := context.WithTimeout(ctx, s.options.Timeout)
	defer cancel()
	return s.gno.source(ctx, path)
}

func (s *Service) Portfolio(ctx context.Context) (data.Portfolio, error) {
	version, err := s.Store.PortfolioVersion(ctx)
	if err != nil {
		return data.Portfolio{}, err
	}
	key := fmt.Sprintf("chainlens:portfolio:%d", version)
	var result data.Portfolio
	if cached, err := s.redis.Get(ctx, key).Bytes(); err == nil && json.Unmarshal(cached, &result) == nil {
		// Snapshots are written after aggregation and can change without a wallet update.
		result.Snapshots, err = s.Store.Snapshots(ctx)
		return result, err
	}
	states, err := s.Store.States(ctx)
	if err != nil {
		return result, err
	}
	var price map[string]json.Number
	var priceErr error
	if slices.ContainsFunc(states, func(state data.State) bool {
		return slices.ContainsFunc(state.Assets, func(asset data.Asset) bool {
			return !asset.Testnet && assetPrice(asset) != ""
		})
	}) {
		price, priceErr = s.prices(ctx)
	}
	result = aggregate(states, price)
	if priceErr != nil {
		result.PricingIssue = "USD prices are temporarily unavailable."
	}
	if raw, err := json.Marshal(result); err == nil {
		_ = s.redis.Set(ctx, key, raw, time.Minute).Err()
	}
	result.Snapshots, err = s.Store.Snapshots(ctx)
	return result, err
}

func (s *Service) prices(ctx context.Context) (map[string]json.Number, error) {
	const key = "chainlens:coin-prices"
	var prices map[string]json.Number
	if cached, err := s.redis.Get(ctx, key).Bytes(); err == nil && json.Unmarshal(cached, &prices) == nil {
		return prices, nil
	}
	var reply map[string]struct{ USD json.Number }
	url := strings.TrimRight(s.options.PriceURL, "/") + "/simple/price?ids=ethereum,polygon-ecosystem-token,usd-coin,tether&vs_currencies=usd"
	headers := map[string]string{}
	if s.options.PriceKey != "" {
		headers["x-cg-demo-api-key"] = s.options.PriceKey
	}
	if err := providerJSON(ctx, s.http, http.MethodGet, url, nil, headers, &reply); err != nil {
		return nil, err
	}
	prices = map[string]json.Number{}
	for id, item := range reply {
		if number, ok := new(big.Rat).SetString(item.USD.String()); ok && number.Sign() > 0 {
			prices[id] = item.USD
		}
	}
	if len(prices) == 0 {
		return nil, errors.New("provider returned no USD quotes")
	}
	if raw, err := json.Marshal(prices); err == nil {
		_ = s.redis.Set(ctx, key, raw, 2*time.Minute).Err()
	}
	return prices, nil
}

func aggregate(states []data.State, prices map[string]json.Number) data.Portfolio {
	result := data.Portfolio{Wallets: states, Assets: []data.Asset{}, Fees: map[string]string{}, Complete: true}
	total := new(big.Rat)
	rollup := map[string]data.Asset{}
	fees := map[string]bool{}
	for _, state := range states {
		if !state.BalanceReady && (state.Wallet.Network != "gno" || state.Wallet.ChainID == "gnoland-1") {
			result.Complete = false
		}
		for _, asset := range state.Assets {
			key := asset.Network + ":" + asset.ChainID + ":" + asset.Contract
			if entry, ok := rollup[key]; ok {
				asset.Amount = new(big.Int).Add(integer(entry.Amount), integer(asset.Amount)).String()
			}
			rollup[key] = asset
		}
		for _, tx := range state.Activity {
			key := state.Wallet.ChainID + ":" + tx.Hash
			if tx.Fee == "" || !strings.EqualFold(tx.From, state.Wallet.Address) || fees[key] {
				continue
			}
			result.Fees[tx.Network] = new(big.Int).Add(integer(result.Fees[tx.Network]), integer(tx.Fee)).String()
			fees[key] = true
		}
	}
	values := map[string]*big.Rat{}
	keys := make([]string, 0, len(rollup))
	for key, asset := range rollup {
		keys = append(keys, key)
		if asset.Testnet {
			continue
		}
		priceID := assetPrice(asset)
		amount := integer(asset.Amount)
		if amount.Sign() == 0 {
			values[key] = new(big.Rat)
			continue
		}
		price, ok := new(big.Rat).SetString(prices[priceID].String())
		if !ok {
			result.Complete = false
			continue
		}
		divisor := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(asset.Decimals)), nil)
		values[key] = new(big.Rat).Mul(new(big.Rat).SetFrac(amount, divisor), price)
		total.Add(total, values[key])
	}
	sort.Strings(keys)
	for _, key := range keys {
		asset := rollup[key]
		if value := values[key]; value != nil {
			text := value.FloatString(2)
			asset.ValueUSD = &text
			if total.Sign() > 0 {
				pct := new(big.Rat).Quo(value, total)
				text := pct.Mul(pct, big.NewRat(100, 1)).FloatString(2)
				asset.Share = &text
			}
		}
		result.Assets = append(result.Assets, asset)
	}
	result.TotalUSD = total.FloatString(2)
	return result
}

func assetPrice(asset data.Asset) string {
	if asset.Contract == "" {
		switch asset.Network {
		case "ethereum":
			return "ethereum"
		case "polygon":
			return "polygon-ecosystem-token"
		}
	}
	for _, token := range supportedTokens[asset.Network] {
		if asset.Contract == token.address {
			return token.price
		}
	}
	return ""
}

func integer(s string) *big.Int {
	if number, ok := new(big.Int).SetString(s, 10); ok {
		return number
	}
	return new(big.Int)
}
