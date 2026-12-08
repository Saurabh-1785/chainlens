package data

import (
	"time"

	"github.com/Saurabh-1785/chainlens/backend/internal/chain"
)

type Wallet struct {
	ID       int64  `json:"id"`
	Network  string `json:"network"`
	ChainID  string `json:"chain_id"`
	Address  string `json:"address"`
	Label    string `json:"label"`
	Low      string `json:"low_balance"`
	Large    string `json:"large_transfer"`
	Revision int64  `json:"-"`
}

type Asset struct {
	Network  string  `json:"network"`
	ChainID  string  `json:"chain_id"`
	Contract string  `json:"contract,omitempty"`
	Symbol   string  `json:"symbol"`
	Amount   string  `json:"amount"`
	Decimals int     `json:"decimals"`
	Testnet  bool    `json:"testnet"`
	ValueUSD *string `json:"value_usd"`
	Share    *string `json:"share_percent"`
}

type Operation struct {
	Kind     string `json:"kind"`
	Method   string `json:"method,omitempty"`
	Contract string `json:"contract,omitempty"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	Amount   string `json:"amount,omitempty"`
	Denom    string `json:"denom,omitempty"`
	Spender  string `json:"spender,omitempty"`
}

type Activity struct {
	chain.Transaction
	Network    string      `json:"network"`
	Time       time.Time   `json:"time"`
	Fee        string      `json:"fee,omitempty"`
	Failure    string      `json:"failure,omitempty"`
	Operations []Operation `json:"operations"`
	Contract   string      `json:"contract,omitempty"`
	Unverified bool        `json:"unverified,omitempty"`
}

type Permission struct {
	Token      string    `json:"token"`
	Spender    string    `json:"spender"`
	Amount     string    `json:"amount"`
	ApprovedAt time.Time `json:"approved_at"`
	LastUse    time.Time `json:"last_observed_use,omitempty"`
	Unlimited  bool      `json:"unlimited"`
	Dormant    bool      `json:"dormant"`
	Stale      bool      `json:"stale,omitempty"`
}

type Incident struct {
	WalletID  int64     `json:"wallet_id"`
	Rule      string    `json:"rule"`
	Subject   string    `json:"subject"`
	Severity  string    `json:"severity"`
	Detail    string    `json:"detail"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
}

type State struct {
	Wallet       Wallet       `json:"wallet"`
	Assets       []Asset      `json:"assets"`
	Activity     []Activity   `json:"activity"`
	Permissions  []Permission `json:"permissions"`
	Updated      time.Time    `json:"updated_at"`
	Issues       []string     `json:"issues"`
	BalanceReady bool         `json:"balance_ready"`
	HistoryReady bool         `json:"history_ready"`
}

type Snapshot struct {
	Time     time.Time `json:"time"`
	TotalUSD string    `json:"total_usd"`
}

type Portfolio struct {
	Assets       []Asset           `json:"assets"`
	TotalUSD     string            `json:"total_usd"`
	Complete     bool              `json:"complete"`
	Fees         map[string]string `json:"fees"`
	Snapshots    []Snapshot        `json:"snapshots"`
	Wallets      []State           `json:"wallets"`
	PricingIssue string            `json:"pricing_issue,omitempty"`
}
