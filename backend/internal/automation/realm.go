package automation

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Saurabh-1785/chainlens/backend/internal/chain"
	"github.com/gnolang/gno/tm2/pkg/crypto"
)

const OnyxRealm = "gno.land/r/g1pjgrt39grq2qf7nflwr7eht5d7kwa64x66pctv/automation"

type Spec struct {
	Recipient string `json:"recipient"`
	Amount    string `json:"amount_ugnot"`
	Max       string `json:"max_ugnot"`
	Total     string `json:"total_ugnot"`
	Interval  string `json:"interval_seconds"`
	Expires   string `json:"expires_at"`
}

func (s Spec) Validate(now time.Time) error {
	recipient, err := crypto.AddressFromBech32(s.Recipient)
	if err != nil || recipient.IsZero() || crypto.AddressToBech32(recipient) != s.Recipient {
		return fmt.Errorf("%w: provide a canonical Gno recipient address", chain.ErrInvalidInput)
	}
	values, err := numbers([]string{s.Amount, s.Max, s.Total, s.Interval, s.Expires})
	if err != nil || values[0] < 1 || values[1] < values[0] || values[2] < values[1] ||
		values[3] < 60 || values[3] > 31536000 || values[4] <= now.Unix() {
		return fmt.Errorf("%w: invalid amount, spending limits, interval or expiry", chain.ErrInvalidInput)
	}
	return nil
}

type Realm struct {
	Gno     *chain.Gno
	Path    string
	ChainID string
}

type Policy struct {
	ID        int64  `json:"id,string"`
	Owner     string `json:"owner"`
	Recipient string `json:"recipient"`
	Keeper    string `json:"keeper"`
	Amount    int64  `json:"amount_ugnot,string"`
	Max       int64  `json:"max_ugnot,string"`
	Total     int64  `json:"total_ugnot,string"`
	Interval  int64  `json:"interval_seconds,string"`
	Expires   int64  `json:"expires_at,string"`
	Next      int64  `json:"next_at,string"`
	Balance   int64  `json:"balance_ugnot,string"`
	Spent     int64  `json:"spent_ugnot,string"`
	Nonce     int64  `json:"nonce,string"`
	Paused    bool   `json:"paused"`
	Cancelled bool   `json:"cancelled"`
}

func (p Policy) Due(keeper string, now int64) bool {
	return keeper == p.Keeper && !p.Paused && !p.Cancelled && now >= p.Next && now < p.Expires &&
		p.Amount > 0 && p.Amount <= p.Max && p.Balance >= p.Amount && p.Total >= p.Amount && p.Spent <= p.Total-p.Amount
}

type Execution struct {
	Nonce  int64  `json:"nonce,string"`
	Amount int64  `json:"amount_ugnot,string"`
	At     int64  `json:"time,string"`
	Height int64  `json:"height,string"`
	Keeper string `json:"keeper"`
}

func (r Realm) lines(ctx context.Context, view string) ([]string, error) {
	if r.Path == "" || r.Gno == nil {
		return nil, errors.New("automation realm is unavailable")
	}
	raw, err := r.Gno.Query(ctx, "vm/qrender", []byte(r.Path+":"+view))
	if err != nil {
		return nil, err
	}
	body := strings.TrimSpace(string(raw))
	if body == "" {
		return nil, nil
	}
	if len(body) > 32<<10 {
		return nil, errors.New("automation realm returned an oversized page")
	}
	return strings.Split(body, "\n"), nil
}

func (r Realm) Policies(ctx context.Context, after int64) ([]Policy, error) {
	lines, err := r.lines(ctx, "scan/"+itoa(after))
	if err != nil {
		return nil, err
	}
	result := []Policy{}
	for _, line := range lines {
		p, err := parsePolicy(line)
		if err != nil || p.ID <= after {
			return nil, errors.New("invalid automation policy page")
		}
		result = append(result, p)
		after = p.ID
	}
	return result, nil
}

func (r Realm) Policy(ctx context.Context, id int64) (Policy, error) {
	lines, err := r.lines(ctx, "policy/"+itoa(id))
	if err != nil {
		return Policy{}, err
	}
	if len(lines) == 0 {
		return Policy{}, chain.ErrNotFound
	}
	p, err := parsePolicy(lines[0])
	if err != nil || p.ID != id {
		return Policy{}, errors.New("automation realm returned a different policy")
	}
	return p, nil
}

func (r Realm) Audit(ctx context.Context, id, offset int64) ([]Execution, error) {
	lines, err := r.lines(ctx, "audit/"+itoa(id)+"/"+itoa(offset))
	if err != nil {
		return nil, err
	}
	result := []Execution{}
	for _, line := range lines {
		fields := strings.Split(line, "|")
		if len(fields) != 5 {
			return nil, errors.New("invalid on-chain audit record")
		}
		n, err := numbers(fields[:4])
		if err != nil {
			return nil, err
		}
		result = append(result, Execution{n[0], n[1], n[2], n[3], fields[4]})
	}
	return result, nil
}

func parsePolicy(line string) (Policy, error) {
	fields := strings.Split(line, "|")
	if len(fields) != 15 {
		return Policy{}, errors.New("invalid on-chain policy")
	}
	id, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		return Policy{}, err
	}
	n, err := numbers(fields[4:13])
	if err != nil {
		return Policy{}, err
	}
	paused, err := strconv.ParseBool(fields[13])
	if err != nil {
		return Policy{}, err
	}
	cancelled, err := strconv.ParseBool(fields[14])
	if err != nil {
		return Policy{}, err
	}
	return Policy{
		ID: id, Owner: fields[1], Recipient: fields[2], Keeper: fields[3],
		Amount: n[0], Max: n[1], Total: n[2], Interval: n[3], Expires: n[4],
		Next: n[5], Balance: n[6], Spent: n[7], Nonce: n[8], Paused: paused, Cancelled: cancelled,
	}, nil
}

func numbers(raw []string) ([]int64, error) {
	out := make([]int64, len(raw))
	for i, value := range raw {
		if value == "" || strings.Trim(value, "0123456789") != "" {
			return nil, errors.New("expected an unsigned decimal")
		}
		number, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return nil, err
		}
		out[i] = number
	}
	return out, nil
}

func itoa(value int64) string { return strconv.FormatInt(value, 10) }
