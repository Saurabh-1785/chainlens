# ChainLens

ChainLens tracks watched wallets on Gno.land Onyx, Ethereum mainnet, and Polygon mainnet. It combines on-chain balances and indexed transaction history with CoinGecko prices, normalizes transactions, and records security findings. The original chain explorer is available from the dashboard sidebar.

## Run locally

Start PostgreSQL with pgvector, Valkey, the Go API, and the Python Copilot with Docker Compose. The API is available at `http://127.0.0.1:8080` after it applies the embedded database migrations.

```sh
cp .env.example .env
docker compose up --build --wait
curl -fsS http://127.0.0.1:8080/api/v1/health
```

Start the React explorer with Node.js 24 and open `http://localhost:5173`.

```sh
cd frontend
npm ci
npm run dev
```

For local Go development, start the data services with `docker compose up -d postgres redis` and run `go run ./backend/cmd/api` from the repo root with Go 1.26. It uses the same defaults as `.env.example` and reads overrides from the process environment. Set `CHAINLENS_API_URL` in the frontend process if the API runs on a different port. A static frontend deployment must route `/api` to the Go service on the same origin.

## API

| GET endpoint | Result |
| --- | --- |
| `/api/v1/health` | PostgreSQL and Redis readiness |
| `/api/v1/chains` | Configured networks |
| `/api/v1/chains/{chain}/height` | Latest block height |
| `/api/v1/chains/{chain}/balances/{address}` | Native wallet balance |
| `/api/v1/chains/{chain}/blocks/{height}` | Block hash, time, and transaction count |
| `/api/v1/chains/{chain}/transactions/{hash}` | Transaction hash, status, block height, and available details |

Use `gno`, `ethereum`, or `polygon` for `{chain}`. Amounts are exact decimal strings in base units. Balances include the currency and decimal precision. Gno transaction hashes accept hex or URL-encoded standard Base64 and are returned as lowercase hex. EVM hashes are returned with a `0x` prefix.

```sh
curl -fsS http://127.0.0.1:8080/api/v1/chains/gno/balances/g1manfred47kzduec920z88wfr64ylksmdcedlf5
curl -fsS http://127.0.0.1:8080/api/v1/chains/ethereum/blocks/26572668
curl -fsS http://127.0.0.1:8080/api/v1/chains/polygon/transactions/0xb019ab1ebeb62dd1e08ec4d76b4b74e412dc67c2fa5eacd34217d42aaa80c0dd
```

Public RPC endpoints are configured in `.env.example`. Onyx's public node has transaction indexing disabled, so the default Gno transaction lookup uses the official Onyx indexer. If you switch to another Gno network, configure its chain ID and matching indexer. Set `GNO_INDEXER_URL=` to use the node's native `tx` RPC when it has transaction indexing enabled. [Gno networks](https://docs.gno.land/resources/gnoland-networks/)

## Portfolio and security

Add up to 20 public addresses on the Portfolio page. The indexer refreshes them every five minutes by default and queues a refresh when a wallet is added or edited. Mainnet pricing covers ETH, POL, native USDC, and USDT on the supported networks. Onyx balances are shown separately. Holdings are recorded in exact base units and hourly snapshots capture completed mainnet valuations. Recent fee totals include only transactions paid by a watched wallet.

Onyx history uses the official Gno indexer. EVM history uses Blockscout and includes token transfer events. Set `BLOCKSCOUT_API_KEY` to use the official multi-network API, or set `ETHEREUM_INDEXER_URL` and `POLYGON_INDEXER_URL` for compatible endpoints. When an EVM explorer is unavailable, ChainLens checks up to 50 matching transactions in a 16-block RPC window and reports the reduced coverage on the wallet. Indexed history uses a bounded recent window and accumulates observations across refreshes. [Blockscout API](https://www.blog.blockscout.com/blockscout-pro-api-postman/)

Low-balance and large-transfer rules are optional per wallet and use native base units, such as wei or ugnot. Permissions come from observed approvals and recent supported-token logs, with current allowances confirmed on-chain. Inactivity means no direct use was observed across a covered 30-day window. Contracts are flagged as unverified when the indexer explicitly reports that status. Gno source review reports local syntax and call-site observations. Security findings describe observed evidence and use low, medium, or high severity.

| Method and endpoint | Result |
| --- | --- |
| `GET /api/v1/wallets` | Watched wallets, last refresh, and observed permissions |
| `POST /api/v1/wallets` | Add a wallet with `network`, `address`, and optional `label` |
| `PUT /api/v1/wallets/{id}` | Set `label`, `low_balance`, and `large_transfer` |
| `DELETE /api/v1/wallets/{id}` | Remove a wallet and its associated records |
| `GET /api/v1/portfolio` | Holdings, valuation, fees, and snapshots |
| `POST /api/v1/portfolio/refresh` | Queue a refresh using an empty JSON object |
| `POST /api/v1/graphql` | Read portfolio fields with GraphQL |
| `GET /api/v1/history?wallet={id}` | Recent persisted history, optionally filtered by wallet |
| `GET /api/v1/intelligence/{chain}/{hash}` | Decoded operations, fee, receipt status, and available error details |
| `GET /api/v1/security/incidents` | Recorded rule findings and severity |
| `GET /api/v1/security/source?path={realm}` | Gno source files and static review notes |

```sh
curl -fsS http://127.0.0.1:8080/api/v1/graphql \
  -H 'Content-Type: application/json' \
  --data '{"query":"{ portfolio { total_usd complete assets { symbol amount value_usd } } }"}'
```

## AI Copilot

Set `GEMINI_API_KEY` in the local `.env` before starting Compose to enable Gemini answers and embeddings. `GEMINI_MODEL` and `GEMINI_EMBEDDING_MODEL` select the models. With no key, Copilot returns live evidence and keyword-matched protocol notes in evidence-only mode. The source catalog contains summaries linked to official Gno, Ethereum, ERC-20, Polygon, and CoinGecko documentation. [Gemini model documentation](https://aistudio.google.com/docs/models/gemini-3.8-flash)

Copilot supports Investigator, Security, Portfolio, and Automation roles. The Go API queues one investigation per failed-execution or high-severity incident. The Copilot page shows its status, answer, and evidence. Automation drafts enter the Studio for review and require a wallet signature for any on-chain action.

When running the Go API locally, start the Python service with its locked dependencies. Set `DATABASE_URL` to the same database as the Go API and keep pgvector available. The defaults connect Python gRPC on port 9091 and the Go tool service on port 9092.

```sh
cd ai
uv run --locked --no-dev uvicorn chainlens_ai.main:app --host 127.0.0.1 --port 8000
```

Start the read-only MCP server over stdio from `ai/` with the Go service running:

```sh
uv run --locked --no-dev python -m chainlens_ai.mcp_server
```

## Automation Studio

Select Onyx (`onyx-1`) in Adena and connect the wallet. Enter the recipient, keeper, payment amount, per-execution limit, lifetime limit, interval, and expiry. Authorize the policy in Adena, then deposit test GNOT into that policy's vault. The minimum interval is 60 seconds. The owner can pause or cancel a policy and withdraw its remaining balance. The designated keeper can execute due payments. The realm holds recipient, budget, cadence, and replay checks, and records each completed payment. [Adena signing documentation](https://docs.adena.app/integrations/transactions/sign-and-send-a-transaction)

To enable the automatic Go keeper, run the API with `AUTOMATION_KEEPER_HOME` pointing to a dedicated Onyx `gnokey` keybase, `AUTOMATION_KEEPER_NAME` set to its account name, and `AUTOMATION_KEEPER_PASSWORD_FILE` set to a local protected file. Use that keeper address when authorizing a policy. Its own test GNOT pays execution fees. The scheduler scans public policies and queues due nonces in Redis Streams. The realm enforces each nonce across retries.

| Onyx deployment | Block | Transaction |
| --- | --- | --- |
| Automation SDK | 1751282 | `wdtpNT08bLN9eDGQwkz/4Bmij3z3ovYElYC8vBmfMyg=` |
| Automation vault | 1751315 | `xKZQykOcjjm+pZ3v1Nrfkn7ZC3YyUP5btoFLzcqnLAA=` |
| First keeper payment | 1751444 | Policy 1, nonce 1 |

[Open the Onyx automation realm](https://onyx.testnets.gno.land/r/g1pjgrt39grq2qf7nflwr7eht5d7kwa64x66pctv/automation)

| Method and endpoint | Result |
| --- | --- |
| `POST /api/v1/copilot` | Role-based response, source evidence, and optional draft |
| `GET /api/v1/copilot/investigations` | Persistent incident investigations |
| `GET /api/v1/automation/config` | Onyx realm and configured keeper |
| `POST /api/v1/automation/validate` | Validate a payment and prepare wallet call arguments |
| `GET /api/v1/automation/policies?after={id}` | Paginated on-chain policies |
| `GET /api/v1/automation/policies/{id}/audit?after={offset}` | Paginated on-chain executions |

## Day 1 realm

The initial read-only realm publishes the ChainLens release version on Onyx (`onyx-1`). The package lives in [realms/chainlens](realms/chainlens). Deployment transaction `qM2kUaOMFz0Y6fw6GkPIy3zgasJw3kx0Ug8Hw0YMq18=`, block `1670963`. [Open the Onyx realm](https://onyx.testnets.gno.land/r/g1pjgrt39grq2qf7nflwr7eht5d7kwa64x66pctv/chainlens)

```sh
gnokey query vm/qrender \
  -data 'gno.land/r/g1pjgrt39grq2qf7nflwr7eht5d7kwa64x66pctv/chainlens:version' \
  -remote https://rpc.onyx.testnets.gno.land:443
```

## Checks

```sh
go test ./...
go vet ./...
npm --prefix frontend run build
docker compose --env-file .env.example config --quiet
```

With the Gno CLI installed, run `gno -C realms test ./chainlens ./automation_sdk ./automation`. GitHub Actions runs the Go, Python, React, Compose, and Gno checks on pushes and pull requests. Set `CHAINLENS_VECTOR_TEST_DSN` to a disposable pgvector database for the Python vector integration test. To run the PostgreSQL and Redis pipeline integration test locally, point `CHAINLENS_TEST_DATABASE` and `CHAINLENS_TEST_REDIS` at dedicated test instances before running `go test ./...`.
