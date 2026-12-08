package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Saurabh-1785/chainlens/backend/internal/data"
	"github.com/Saurabh-1785/chainlens/backend/internal/store"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

var maxAllowance = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))

func permissionKey(token, spender string) string {
	return strings.ToLower(token + ":" + spender)
}

func (s evmSource) permissions(ctx context.Context, owner string, known []data.Permission, items []data.Activity, coverage historyCoverage) ([]data.Permission, bool) {
	discovered := map[string]data.Permission{}
	for _, permission := range known {
		discovered[permissionKey(permission.Token, permission.Spender)] = permission
	}
	for _, tx := range items {
		if tx.Status != "success" {
			continue
		}
		for _, op := range tx.Operations {
			if op.Kind != "approval" || !strings.EqualFold(op.From, owner) ||
				!common.IsHexAddress(op.Contract) || !common.IsHexAddress(op.Spender) {
				continue
			}
			key := permissionKey(op.Contract, op.Spender)
			previous := discovered[key]
			if previous.Token == "" || tx.Time.After(previous.ApprovedAt) {
				previous.Token, previous.Spender, previous.ApprovedAt = op.Contract, op.Spender, tx.Time
				discovered[key] = previous
			}
		}
	}
	latest, err := s.adapter.Client().BlockNumber(ctx)
	partial := err != nil
	if err == nil {
		tokens := []common.Address{}
		for _, token := range supportedTokens[s.network] {
			tokens = append(tokens, common.HexToAddress(token.address))
		}
		start := latest - min(latest, 2047)
		logs, err := s.adapter.Client().FilterLogs(ctx, ethereum.FilterQuery{
			FromBlock: new(big.Int).SetUint64(start), ToBlock: new(big.Int).SetUint64(latest), Addresses: tokens,
			Topics: [][]common.Hash{{approvalTopic}, {common.BytesToHash(common.HexToAddress(owner).Bytes())}},
		})
		partial = err != nil
		for i := range logs {
			op, ok := decodeLog(&logs[i], "")
			if !ok {
				continue
			}
			key := permissionKey(op.Contract, op.Spender)
			permission := discovered[key]
			var stamp time.Time
			if logs[i].BlockTimestamp != 0 {
				stamp = time.Unix(int64(logs[i].BlockTimestamp), 0).UTC()
			}
			if permission.Token == "" || stamp.After(permission.ApprovedAt) {
				permission.Token, permission.Spender, permission.ApprovedAt = op.Contract, op.Spender, stamp
				discovered[key] = permission
			}
		}
	}
	cutoff := time.Now().UTC().Add(-30 * 24 * time.Hour)
	unknownUse := map[string]bool{}
	for _, tx := range items {
		if tx.Status != "success" {
			continue
		}
		for _, op := range tx.Operations {
			if op.Kind != "transfer" || !strings.EqualFold(op.From, owner) {
				continue
			}
			if op.Spender == "" && op.Method == "Transfer" && (tx.Time.IsZero() || tx.Time.After(cutoff)) &&
				!strings.EqualFold(tx.From, owner) {
				unknownUse[strings.ToLower(op.Contract)] = true
			}
			key := permissionKey(op.Contract, op.Spender)
			permission, ok := discovered[key]
			if ok && tx.Time.After(permission.LastUse) {
				permission.LastUse = tx.Time
				discovered[key] = permission
			}
		}
	}
	result := []data.Permission{}
	keys := make([]string, 0, len(discovered))
	for key := range discovered {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		x, y := discovered[keys[i]], discovered[keys[j]]
		if !x.ApprovedAt.Equal(y.ApprovedAt) {
			return x.ApprovedAt.After(y.ApprovedAt)
		}
		return keys[i] < keys[j]
	})
	for _, key := range keys[:min(40, len(keys))] {
		permission := discovered[key]
		amount, err := s.readToken(ctx, permission.Token, "allowance", owner, permission.Spender)
		if err != nil {
			if permission.Amount != "" {
				permission.Stale = true
				result = append(result, permission)
			}
			partial = true
			continue
		}
		if amount.Sign() == 0 {
			continue
		}
		permission.Amount, permission.Stale = amount.String(), false
		permission.Unlimited = amount.Cmp(maxAllowance) == 0
		permission.Dormant = dormantPermission(permission, coverage, cutoff, unknownUse[strings.ToLower(permission.Token)])
		result = append(result, permission)
	}
	return result, partial || len(keys) > 40
}

func dormantPermission(permission data.Permission, coverage historyCoverage, cutoff time.Time, unknownUse bool) bool {
	return coverage.indexed && !coverage.tokenStart.IsZero() && !coverage.tokenStart.After(cutoff) && !unknownUse &&
		!permission.ApprovedAt.IsZero() && permission.ApprovedAt.Before(cutoff) && permission.LastUse.Before(cutoff)
}

func detect(state data.State) []data.Incident {
	now := state.Updated
	findings := []data.Incident{}
	add := func(rule, subject, severity, detail string, seen time.Time) {
		if seen.IsZero() {
			seen = now
		}
		findings = append(findings, data.Incident{WalletID: state.Wallet.ID, Rule: rule, Subject: subject,
			Severity: severity, Detail: detail, LastSeen: seen})
	}
	if state.BalanceReady && state.Wallet.Low != "" {
		for _, asset := range state.Assets {
			if asset.Contract == "" && integer(asset.Amount).Cmp(integer(state.Wallet.Low)) < 0 {
				add("low_balance", asset.Symbol, "medium",
					fmt.Sprintf("The native balance is below the configured threshold of %s base units.", state.Wallet.Low), now)
			}
		}
	}
	for _, permission := range state.Permissions {
		if permission.Stale {
			continue
		}
		key := permissionKey(permission.Token, permission.Spender)
		if permission.Unlimited {
			add("unlimited_allowance", key, "high", "This spender has the maximum ERC-20 allowance for the token.", now)
		}
		if permission.Dormant {
			add("dormant_permission", key, "medium",
				"The allowance is active, and no direct use was observed in the indexed history in the past 30 days.", now)
		}
	}
	for _, tx := range state.Activity {
		if !strings.EqualFold(tx.From, state.Wallet.Address) {
			continue
		}
		if tx.Status == "failed" {
			add("failed_execution", tx.Hash, "medium", firstText(tx.Failure, "The chain recorded a failed execution."), tx.Time)
			continue
		}
		if tx.Unverified {
			add("unverified_contract", tx.Contract, "low", "The indexer reports that the contract source is unverified.", tx.Time)
		}
		if state.Wallet.Large == "" || tx.Status != "success" {
			continue
		}
		amount := new(big.Int)
		for _, op := range tx.Operations {
			if (op.Denom == "native" || op.Denom == "ugnot") &&
				(op.Kind == "transfer" || op.Kind == "contract_call" || op.Kind == "deployment") &&
				strings.EqualFold(op.From, state.Wallet.Address) && !strings.EqualFold(op.To, op.From) {
				amount.Add(amount, integer(op.Amount))
			}
		}
		if amount.Cmp(integer(state.Wallet.Large)) > 0 {
			add("large_transfer", tx.Hash, "high",
				fmt.Sprintf("Outgoing native value of %s base units exceeded the configured threshold.", amount), tx.Time)
		}
	}
	return findings
}

const (
	stream = "chainlens:wallet-observations"
	group  = "security"
)

func (s *Service) RunOutbox(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for range 25 {
				attempt, cancel := context.WithTimeout(ctx, 4*time.Second)
				published, err := s.Store.PublishOutbox(attempt, func(ctx context.Context, event store.OutboxEvent) error {
					return s.redis.XAdd(ctx, &redis.XAddArgs{Stream: stream, Values: map[string]any{
						"wallet_id": event.WalletID, "revision": event.Revision, "state": string(event.Payload),
					}}).Err()
				})
				cancel()
				if err != nil {
					if ctx.Err() == nil {
						slog.Warn("security outbox delivery failed", "error", err)
					}
					break
				}
				if !published {
					break
				}
			}
		}
	}
}

func (s *Service) RunSecurity(ctx context.Context) {
	consumer := uuid.NewString()
	for ctx.Err() == nil {
		err := s.redis.XGroupCreateMkStream(ctx, stream, group, "0").Err()
		if err == nil || strings.HasPrefix(err.Error(), "BUSYGROUP") {
			s.consume(ctx, consumer)
		} else if ctx.Err() == nil {
			slog.Warn("security group unavailable")
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

func (s *Service) consume(ctx context.Context, consumer string) {
	nextClaim := time.Time{}
	cursor := "0-0"
	for ctx.Err() == nil {
		if time.Now().After(nextClaim) {
			messages, next, err := s.redis.XAutoClaim(ctx, &redis.XAutoClaimArgs{
				Stream: stream, Group: group, Consumer: consumer, Start: cursor, MinIdle: 30 * time.Second, Count: 20,
			}).Result()
			if err != nil && !errors.Is(err, redis.Nil) {
				return
			}
			for _, message := range messages {
				s.process(ctx, message)
			}
			cursor = next
			if cursor == "0-0" || cursor == "" {
				cursor = "0-0"
				nextClaim = time.Now().Add(5 * time.Second)
			}
		}
		results, err := s.redis.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group: group, Consumer: consumer, Streams: []string{stream, ">"}, Count: 20, Block: time.Second,
		}).Result()
		if errors.Is(err, redis.Nil) {
			continue
		}
		if err != nil {
			return
		}
		for _, batch := range results {
			for _, message := range batch.Messages {
				s.process(ctx, message)
			}
		}
	}
}

func (s *Service) process(ctx context.Context, message redis.XMessage) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var event data.State
	state, ok := message.Values["state"].(string)
	revision, versionErr := strconv.ParseInt(fmt.Sprint(message.Values["revision"]), 10, 64)
	if ok && versionErr == nil && json.Unmarshal([]byte(state), &event) == nil && event.Wallet.ID > 0 {
		if err := s.Store.SaveIncidents(ctx, event.Wallet.ID, revision, detect(event)); err != nil {
			slog.Warn("incident persistence failed", "error", err)
			return
		}
	} else {
		slog.Warn("discarding malformed security event", "id", message.ID)
	}
	_, _ = s.redis.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		pipe.XAck(ctx, stream, group, message.ID)
		pipe.XDel(ctx, stream, message.ID)
		return nil
	})
}
