package copilot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/Saurabh-1785/chainlens/backend/internal/automation"
	"github.com/Saurabh-1785/chainlens/backend/internal/chain"
	"github.com/Saurabh-1785/chainlens/backend/internal/engine"
	pb "github.com/Saurabh-1785/chainlens/backend/internal/rpc/chainlensv1"
	"github.com/Saurabh-1785/chainlens/backend/internal/store"
	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Tools struct {
	pb.UnimplementedBlockchainToolsServer
	Engine   *engine.Service
	Networks map[string]chain.ChainAdapter
}

func (s *Tools) Read(ctx context.Context, req *pb.ToolRequest) (*pb.ToolResponse, error) {
	a := req.GetArguments()
	for _, value := range a {
		if len(value) == 0 || len(value) > 220 {
			return nil, status.Error(codes.InvalidArgument, "invalid read arguments")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var payload any
	var title, reference string
	var err error
	switch req.GetName() {
	case "transaction":
		if len(a) != 2 || a["chain"] == "" || a["hash"] == "" {
			return nil, status.Error(codes.InvalidArgument, "chain and hash required")
		}
		tx, failure := s.Engine.Inspect(ctx, a["chain"], a["hash"])
		payload, err, title = tx, failure, fmt.Sprintf("%s transaction %s", a["chain"], tx.Hash)
		reference = "/#transactions/" + url.PathEscape(a["chain"]) + "/" + url.PathEscape(tx.Hash)
	case "balance":
		adapter := s.Networks[a["chain"]]
		if len(a) != 2 || adapter == nil || a["address"] == "" {
			return nil, status.Error(codes.InvalidArgument, "chain and address required")
		}
		payload, err = adapter.GetBalance(ctx, a["address"])
		title = a["chain"] + " native balance"
	case "portfolio":
		if len(a) != 0 {
			return nil, status.Error(codes.InvalidArgument, "portfolio takes no arguments")
		}
		view, failure := s.Engine.Portfolio(ctx)
		view.Wallets, view.Snapshots = nil, nil
		payload, err, title, reference = view, failure, "Watched portfolio", "/#portfolio"
	case "incidents":
		if len(a) != 0 {
			return nil, status.Error(codes.InvalidArgument, "incidents takes no arguments")
		}
		incidents, failure := s.Engine.Store.Incidents(ctx)
		payload, err, title, reference = incidents[:min(20, len(incidents))], failure, "Watchlist incidents", "/#security"
	case "realm_source":
		if len(a) != 1 || a["path"] == "" {
			return nil, status.Error(codes.InvalidArgument, "realm path required")
		}
		files, failure := s.Engine.Source(ctx, a["path"])
		for i := range files {
			runes := []rune(files[i].Source)
			files[i].Source = string(runes[:min(1800, len(runes))])
		}
		payload, err, title = files[:min(4, len(files))], failure, "Gno source: "+a["path"]
	default:
		return nil, status.Error(codes.InvalidArgument, "unknown read tool")
	}
	switch {
	case errors.Is(err, chain.ErrInvalidInput):
		return nil, status.Error(codes.InvalidArgument, "invalid chain evidence input")
	case errors.Is(err, chain.ErrNotFound):
		return nil, status.Error(codes.NotFound, "chain evidence not found")
	case err != nil:
		return nil, status.Error(codes.Unavailable, "chain evidence unavailable")
	}
	raw, err := json.Marshal(payload)
	if err != nil || len(raw) > 128<<10 {
		return nil, status.Error(codes.ResourceExhausted, "chain evidence exceeds response limit")
	}
	return &pb.ToolResponse{PayloadJson: raw, Title: title, Url: reference}, nil
}

type Service struct {
	Client pb.CopilotClient
	Store  *store.Store
}

type Input struct {
	Role     string `json:"role"`
	Question string `json:"question"`
	Chain    string `json:"chain"`
	Hash     string `json:"hash"`
}

func (s *Service) Ask(ctx context.Context, input Input, incident json.RawMessage) (*pb.AskResponse, error) {
	input.Question = strings.TrimSpace(input.Question)
	switch input.Role {
	case "investigator", "security", "portfolio", "automation":
	default:
		return nil, chain.ErrInvalidInput
	}
	if input.Question == "" || len([]rune(input.Question)) > 2000 || len(input.Hash) > 100 ||
		(input.Chain == "") != (input.Hash == "") {
		return nil, chain.ErrInvalidInput
	}
	response, err := s.Client.Ask(ctx, &pb.AskRequest{Role: input.Role, Question: input.Question,
		Chain: input.Chain, TransactionHash: input.Hash, IncidentJson: incident})
	if err != nil {
		return nil, err
	}
	if p := response.GetProposal(); p != nil {
		spec := automation.Spec{
			Recipient: p.Recipient, Amount: p.AmountUgnot, Max: p.MaxUgnot, Total: p.TotalUgnot,
			Interval: p.IntervalSeconds, Expires: p.ExpiresAt,
		}
		if input.Role != "automation" || spec.Validate(time.Now()) != nil {
			response.Proposal = nil
		}
	}
	return response, nil
}

func (s *Service) RunInvestigations(ctx context.Context) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			job, err := s.Store.ClaimInvestigation(ctx)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				if ctx.Err() == nil {
					slog.Warn("could not claim Copilot investigation")
				}
				continue
			}
			s.investigate(ctx, job)
		}
	}
}

func (s *Service) investigate(ctx context.Context, job store.Investigation) {
	call, cancel := context.WithTimeout(ctx, 38*time.Second)
	defer cancel()
	input := Input{Role: "security", Question: "Explain this watchlist incident using the recorded evidence and relevant protocol documentation."}
	if job.Rule == "failed_execution" || job.Rule == "large_transfer" {
		input.Role, input.Chain, input.Hash = "investigator", job.Network, job.Subject
	}
	response, err := s.Ask(call, input, job.Incident)
	var raw json.RawMessage
	if err == nil {
		raw, _ = json.Marshal(response)
	}
	finish, finishCancel := context.WithTimeout(ctx, 5*time.Second)
	defer finishCancel()
	if err := s.Store.FinishInvestigation(finish, job, raw); err != nil && ctx.Err() == nil {
		slog.Warn("could not persist Copilot investigation")
	}
}
