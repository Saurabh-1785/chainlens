package store

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
)

type Investigation struct {
	ID       int64           `json:"id"`
	WalletID int64           `json:"wallet_id"`
	Rule     string          `json:"rule"`
	Subject  string          `json:"subject"`
	Network  string          `json:"network"`
	Incident json.RawMessage `json:"incident"`
	State    string          `json:"state"`
	Attempts int             `json:"attempts"`
	Result   json.RawMessage `json:"result"`
}

const investigationFields = "id,wallet_id,rule,subject,network,incident,state,attempts,result"

func (s *Store) Investigations(ctx context.Context) ([]Investigation, error) {
	rows, err := s.pool.Query(ctx, "SELECT "+investigationFields+" FROM ai_investigations ORDER BY id DESC LIMIT 100")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Investigation])
}

func (s *Store) ClaimInvestigation(ctx context.Context) (Investigation, error) {
	_, err := s.pool.Exec(ctx, `UPDATE ai_investigations SET state='failed'
		WHERE state='running' AND attempts>=4 AND next_at<=now()`)
	if err != nil {
		return Investigation{}, err
	}
	row := s.pool.QueryRow(ctx, `UPDATE ai_investigations SET state='running', attempts=attempts+1, next_at=now()+interval '90 seconds'
		WHERE id=(SELECT id FROM ai_investigations WHERE state IN ('pending','running')
			AND attempts<4 AND next_at<=now() ORDER BY next_at,id FOR UPDATE SKIP LOCKED LIMIT 1)
		RETURNING `+investigationFields)
	var job Investigation
	err = row.Scan(&job.ID, &job.WalletID, &job.Rule, &job.Subject, &job.Network, &job.Incident,
		&job.State, &job.Attempts, &job.Result)
	return job, err
}

func (s *Store) FinishInvestigation(ctx context.Context, job Investigation, result json.RawMessage) error {
	if len(result) != 0 {
		_, err := s.pool.Exec(ctx, `UPDATE ai_investigations SET state='done',result=$3
			WHERE id=$1 AND attempts=$2 AND state='running'`, job.ID, job.Attempts, result)
		return err
	}
	_, err := s.pool.Exec(ctx, `UPDATE ai_investigations SET
		state=CASE WHEN attempts>=4 THEN 'failed' ELSE 'pending' END, next_at=now()+interval '30 seconds' * attempts
		WHERE id=$1 AND attempts=$2 AND state='running'`, job.ID, job.Attempts)
	return err
}
