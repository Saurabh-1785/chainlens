package automation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/Saurabh-1785/chainlens/backend/internal/chain"
	"github.com/gnolang/gno/gno.land/pkg/gnoclient"
	"github.com/gnolang/gno/gno.land/pkg/sdk/vm"
	"github.com/gnolang/gno/tm2/pkg/amino"
	"github.com/gnolang/gno/tm2/pkg/crypto"
	"github.com/gnolang/gno/tm2/pkg/crypto/keys"
	"github.com/gnolang/gno/tm2/pkg/std"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

type Keeper struct {
	realm   Realm
	redis   *redis.Client
	sdk     gnoclient.Client
	address crypto.Address
	stream  string
}

func NewKeeper(realm Realm, cache *redis.Client, home, name, passwordFile string) (*Keeper, error) {
	if home == "" || name == "" || passwordFile == "" || realm.ChainID != "onyx-1" || realm.Path != OnyxRealm {
		return nil, errors.New("keeper requires all credentials and the published Onyx realm")
	}
	if _, err := os.Stat(home); err != nil {
		return nil, errors.New("keeper keybase unavailable")
	}
	password, err := os.ReadFile(passwordFile)
	if err != nil {
		return nil, errors.New("keeper password file unavailable")
	}
	keybase, err := keys.NewKeyBaseFromDir(home)
	if err != nil {
		return nil, errors.New("keeper keybase unavailable")
	}
	signer := gnoclient.SignerFromKeybase{Keybase: keybase, Account: name,
		Password: strings.TrimRight(string(password), "\r\n"), ChainID: realm.ChainID}
	identity, err := signer.Info()
	if err != nil {
		return nil, errors.New("keeper account unavailable")
	}
	address := identity.GetAddress()
	return &Keeper{realm: realm, redis: cache, sdk: gnoclient.Client{Signer: signer, RPCClient: realm.Gno.RPC()},
		address: address, stream: "chainlens:automation:" + realm.ChainID + ":" + address.String()}, nil
}

func (k *Keeper) Address() string { return k.address.String() }

var queuePayment = redis.NewScript(`
	if redis.call('SET', KEYS[2], '1', 'PX', 90000, 'NX') then
	  return redis.call('XADD', KEYS[1], '*', 'policy', ARGV[1], 'nonce', ARGV[2])
	end
	return ''
`)

var releaseSigner = redis.NewScript(`
	if redis.call('GET', KEYS[1]) == ARGV[1] then return redis.call('DEL', KEYS[1]) end
	return 0
`)

func (k *Keeper) Schedule(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	var after int64
	for ctx.Err() == nil {
		batch, cancel := context.WithTimeout(ctx, 15*time.Second)
		page, err := k.realm.Policies(batch, after)
		if err == nil {
			now := time.Now().Unix()
			for _, policy := range page {
				if policy.Due(k.Address(), now) {
					policyID, nonce := itoa(policy.ID), itoa(policy.Nonce)
					dedup := k.stream + ":queued:" + policyID + ":" + nonce
					if err = queuePayment.Run(batch, k.redis, []string{k.stream, dedup}, policyID, nonce).Err(); err != nil {
						break
					}
				}
				after = policy.ID
			}
			if len(page) < 32 {
				after = 0
			}
		}
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Warn("automation scheduler could not refresh")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (k *Keeper) Work(ctx context.Context) {
	const group = "payments"
	consumer := uuid.NewString()
	cursor := "0-0"
	for ctx.Err() == nil {
		err := k.redis.XGroupCreateMkStream(ctx, k.stream, group, "0").Err()
		if err != nil && !strings.HasPrefix(err.Error(), "BUSYGROUP") {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
				continue
			}
		}
		pending, next, _ := k.redis.XAutoClaim(ctx, &redis.XAutoClaimArgs{
			Stream: k.stream, Group: group, Consumer: consumer, MinIdle: 45 * time.Second, Start: cursor, Count: 8,
		}).Result()
		if next != "" {
			cursor = next
		}
		for _, job := range pending {
			k.handle(ctx, job, group)
		}
		batches, err := k.redis.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group: group, Consumer: consumer, Streams: []string{k.stream, ">"}, Count: 4, Block: 2 * time.Second,
		}).Result()
		if err != nil && !errors.Is(err, redis.Nil) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
		for _, batch := range batches {
			for _, job := range batch.Messages {
				k.handle(ctx, job, group)
			}
		}
	}
}

func (k *Keeper) handle(parent context.Context, job redis.XMessage, group string) {
	ctx, cancel := context.WithTimeout(parent, 35*time.Second)
	defer cancel()
	values, malformed := numbers([]string{fmt.Sprint(job.Values["policy"]), fmt.Sprint(job.Values["nonce"])})
	if malformed == nil {
		lock := k.stream + ":signer"
		token := uuid.NewString()
		acquired, err := k.redis.SetNX(ctx, lock, token, 80*time.Second).Result()
		if err != nil || !acquired {
			return
		}
		defer func() {
			release, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = releaseSigner.Run(release, k.redis, []string{lock}, token).Err()
		}()
		if err := k.execute(ctx, values[0], values[1]); err != nil {
			slog.Warn("automation payment awaiting retry", "policy", values[0], "nonce", values[1], "reason", err.Error())
			return
		}
	}
	_, _ = k.redis.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		pipe.XAck(ctx, k.stream, group, job.ID)
		pipe.XDel(ctx, k.stream, job.ID)
		return nil
	})
}

func (k *Keeper) execute(ctx context.Context, id, nonce int64) error {
	p, err := k.realm.Policy(ctx, id)
	if errors.Is(err, chain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return errors.New("policy query failed")
	}
	if p.Nonce != nonce || !p.Due(k.Address(), time.Now().Unix()) {
		return nil
	}
	msg := vm.NewMsgCall(k.address, nil, k.realm.Path, "Execute", []string{itoa(id), itoa(nonce)})
	msg.MaxDeposit = std.Coins{std.NewCoin("ugnot", 1500000)}
	tx, err := gnoclient.NewCallTx(gnoclient.BaseTxCfg{GasFee: "10000ugnot", GasWanted: 8000000}, msg)
	if err != nil {
		return errors.New("unable to create payment")
	}
	signed, err := k.sdk.SignTx(*tx, 0, 0)
	if err != nil {
		return errors.New("unable to sign payment")
	}
	raw, err := amino.Marshal(*signed)
	if err != nil {
		return errors.New("unable to encode payment")
	}
	result, err := k.realm.Gno.RPC().BroadcastTxCommit(ctx, raw)
	if err != nil {
		return errors.New("payment broadcast was not confirmed")
	}
	if result.CheckTx.Error != nil {
		return fmt.Errorf("on-chain check rejected payment (%T)", result.CheckTx.Error)
	}
	if result.DeliverTx.Error != nil {
		return fmt.Errorf("on-chain execution rejected payment (%T)", result.DeliverTx.Error)
	}
	slog.Info("automation payment committed", "policy", id, "nonce", nonce, "height", result.Height)
	return nil
}
