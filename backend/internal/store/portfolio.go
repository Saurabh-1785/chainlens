package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/Saurabh-1785/chainlens/backend/internal/data"
	"github.com/jackc/pgx/v5"
)

var (
	ErrWalletLimit = errors.New("watchlist is full")
	ErrDuplicate   = errors.New("wallet is already watched")
)

const walletFields = "id, network, chain_id, address, label, low_balance, large_transfer, revision"

func scanWallet(row pgx.Row, wallet *data.Wallet) error {
	return row.Scan(&wallet.ID, &wallet.Network, &wallet.ChainID, &wallet.Address,
		&wallet.Label, &wallet.Low, &wallet.Large, &wallet.Revision)
}

func (s *Store) CreateWallet(ctx context.Context, wallet data.Wallet) (data.Wallet, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wallet, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(634529002)"); err != nil {
		return wallet, err
	}
	var count int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM wallets").Scan(&count); err != nil {
		return wallet, err
	}
	if count >= 20 {
		return wallet, ErrWalletLimit
	}
	row := tx.QueryRow(ctx, `
		INSERT INTO wallets (network, chain_id, address, label, low_balance, large_transfer)
		VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING RETURNING `+walletFields,
		wallet.Network, wallet.ChainID, wallet.Address, wallet.Label, wallet.Low, wallet.Large)
	if err := scanWallet(row, &wallet); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return wallet, ErrDuplicate
		}
		return wallet, err
	}
	return wallet, bumpAndCommit(ctx, tx)
}

func (s *Store) UpdateWallet(ctx context.Context, id int64, label, low, large string) (data.Wallet, error) {
	var wallet data.Wallet
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wallet, err
	}
	defer tx.Rollback(ctx)
	row := tx.QueryRow(ctx, `UPDATE wallets SET label=$2, low_balance=$3, large_transfer=$4, revision=revision+1
		WHERE id=$1 RETURNING `+walletFields, id, label, low, large)
	if err := scanWallet(row, &wallet); err != nil {
		return wallet, err
	}
	return wallet, bumpAndCommit(ctx, tx)
}

func (s *Store) DeleteWallet(ctx context.Context, id int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, "DELETE FROM wallets WHERE id=$1", id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return bumpAndCommit(ctx, tx)
}

func bumpAndCommit(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, "UPDATE portfolio_version SET version=version+1"); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) PortfolioVersion(ctx context.Context) (int64, error) {
	var version int64
	err := s.pool.QueryRow(ctx, "SELECT version FROM portfolio_version").Scan(&version)
	return version, err
}

func (s *Store) States(ctx context.Context) ([]data.State, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT w.id,w.network,w.chain_id,w.address,w.label,w.low_balance,w.large_transfer,w.revision,ws.payload
		FROM wallets w LEFT JOIN wallet_states ws ON ws.wallet_id=w.id ORDER BY w.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := []data.State{}
	for rows.Next() {
		var wallet data.Wallet
		var payload []byte
		if err := rows.Scan(&wallet.ID, &wallet.Network, &wallet.ChainID, &wallet.Address, &wallet.Label,
			&wallet.Low, &wallet.Large, &wallet.Revision, &payload); err != nil {
			return nil, err
		}
		state := data.State{}
		if payload != nil {
			if err := json.Unmarshal(payload, &state); err != nil {
				return nil, err
			}
		}
		state.Wallet = wallet
		states = append(states, state)
	}
	return states, rows.Err()
}

func (s *Store) SaveState(ctx context.Context, state data.State) error {
	// Match PostgreSQL timestamp precision for both JSON storage and SQL arguments.
	state.Updated = state.Updated.Truncate(time.Microsecond)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var revision int64
	err = tx.QueryRow(ctx, "SELECT revision FROM wallets WHERE id=$1 FOR UPDATE", state.Wallet.ID).Scan(&revision)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && revision != state.Wallet.Revision) {
		return nil
	}
	if err != nil {
		return err
	}
	var newer bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM wallet_states WHERE wallet_id=$1
		AND (payload->>'updated_at')::timestamptz > $2)`, state.Wallet.ID, state.Updated).Scan(&newer); err != nil {
		return err
	}
	if newer {
		return nil
	}
	// Persist durable history, while keeping the current provider window for permission evidence.
	for _, activity := range state.Activity {
		if _, err := tx.Exec(ctx, `INSERT INTO wallet_transactions (wallet_id,hash,occurred_at,payload)
			VALUES ($1,$2,$3,$4) ON CONFLICT(wallet_id,hash) DO UPDATE
			SET occurred_at=EXCLUDED.occurred_at, payload=EXCLUDED.payload`,
			state.Wallet.ID, activity.Hash, activity.Time, activity); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO wallet_states (wallet_id,payload) VALUES ($1,$2)
		ON CONFLICT(wallet_id) DO UPDATE SET payload=EXCLUDED.payload`, state.Wallet.ID, state); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "INSERT INTO security_outbox (wallet_id,revision,payload) VALUES ($1,$2,$3)",
		state.Wallet.ID, revision, state); err != nil {
		return err
	}
	return bumpAndCommit(ctx, tx)
}

func (s *Store) History(ctx context.Context, walletID int64) ([]data.Activity, error) {
	rows, err := s.pool.Query(ctx, `SELECT payload,occurred_at FROM (
		SELECT DISTINCT ON (w.network,w.chain_id,t.hash) t.payload,t.occurred_at
		FROM wallet_transactions t JOIN wallets w ON w.id=t.wallet_id
		WHERE ($1=0 OR w.id=$1) ORDER BY w.network,w.chain_id,t.hash,t.occurred_at DESC
		) history ORDER BY occurred_at DESC LIMIT 300`, walletID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []data.Activity{}
	for rows.Next() {
		var activity data.Activity
		var occurred time.Time
		if err := rows.Scan(&activity, &occurred); err != nil {
			return nil, err
		}
		result = append(result, activity)
	}
	return result, rows.Err()
}

func (s *Store) RecordSnapshot(ctx context.Context, sample data.Snapshot) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO portfolio_snapshots (bucket,total_usd) VALUES ($1,$2)
		ON CONFLICT(bucket) DO UPDATE SET total_usd=EXCLUDED.total_usd`, sample.Time, sample.TotalUSD)
	return err
}

func (s *Store) Snapshots(ctx context.Context) ([]data.Snapshot, error) {
	rows, err := s.pool.Query(ctx, `SELECT bucket,total_usd FROM
		(SELECT bucket,total_usd FROM portfolio_snapshots ORDER BY bucket DESC LIMIT 120) samples
		ORDER BY bucket`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[data.Snapshot])
}

type OutboxEvent struct {
	ID       int64
	WalletID int64
	Revision int64
	Payload  []byte
}

func (s *Store) PublishOutbox(ctx context.Context, publish func(context.Context, OutboxEvent) error) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var event OutboxEvent
	err = tx.QueryRow(ctx, `SELECT id,wallet_id,revision,payload FROM security_outbox
		ORDER BY id FOR UPDATE SKIP LOCKED LIMIT 1`).Scan(&event.ID, &event.WalletID, &event.Revision, &event.Payload)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := publish(ctx, event); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM security_outbox WHERE id=$1", event.ID); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

func (s *Store) SaveIncidents(ctx context.Context, walletID, revision int64, incidents []data.Incident) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var current int64
	err = tx.QueryRow(ctx, "SELECT revision FROM wallets WHERE id=$1 FOR SHARE", walletID).Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && revision != current) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, i := range incidents {
		if _, err := tx.Exec(ctx, `INSERT INTO incidents (wallet_id,rule,subject,severity,detail,first_seen,last_seen)
			VALUES ($1,$2,$3,$4,$5,$6,$6)
			ON CONFLICT(wallet_id,rule,subject) DO UPDATE SET
			first_seen=least(incidents.first_seen,EXCLUDED.first_seen),
			last_seen=greatest(incidents.last_seen,EXCLUDED.last_seen),
			detail=CASE WHEN EXCLUDED.last_seen>=incidents.last_seen THEN EXCLUDED.detail ELSE incidents.detail END`,
			walletID, i.Rule, i.Subject, i.Severity, i.Detail, i.LastSeen); err != nil {
			return err
		}
		if i.Rule == "failed_execution" || i.Severity == "high" {
			if _, err := tx.Exec(ctx, `INSERT INTO ai_investigations (wallet_id,rule,subject,network,incident)
				SELECT id,$2,$3,network,$4 FROM wallets WHERE id=$1 ON CONFLICT DO NOTHING`,
				walletID, i.Rule, i.Subject, i); err != nil {
				return err
			}
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) Incidents(ctx context.Context) ([]data.Incident, error) {
	rows, err := s.pool.Query(ctx, `SELECT wallet_id,rule,subject,severity,detail,first_seen,last_seen
		FROM incidents ORDER BY last_seen DESC,wallet_id,rule,subject LIMIT 300`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[data.Incident])
}
