# ChainLens — 7-Day Development Roadmap

**Project:** AI-Powered Multichain Intelligence, Security & Automation Platform

The project is divided into seven interconnected development phases. Each day introduces multiple technologies, implements a functional module, and builds upon the previous day's work. The goal is a working, deployed, end-to-end product by Day 7, with **Gno.land as the core blockchain infrastructure**.

| Day | Phase | Major technologies |
|---|---|---|
| 1 | Foundation & Blockchain Integration | Go, Gno, RPC, PostgreSQL, Docker |
| 2 | Multichain Portfolio & Data Engine | Redis, GraphQL, Indexing, React |
| 3 | Transaction Intelligence & Security | ABI, Static Analysis, Redis Streams |
| 4 | Agentic AI & Knowledge Engine | Gemini, RAG, MCP, gRPC, pgvector |
| 5 | On-chain Automation & Trust Layer | Gno Realms, Scheduler, Worker Pools |
| 6 | Advanced Analytics & Monitoring | Bridge APIs, SSE, Webhooks, SQL |
| 7 | Integration, Testing & Deployment | CI/CD, OpenTelemetry, Docker, Testing |

---

## Day 1 — Project Foundation & Blockchain Integration

**Objective:** Establish the architecture, database, backend infrastructure and actual blockchain connectivity.

### Technologies

Golang, Gno, GnoVM, gnoclient, go-ethereum, PostgreSQL, JSON-RPC, Docker Compose, React, TypeScript, GitHub Actions.

### Implementation checklist

- [x] Initialize the monorepo and directory structure.
- [x] Create Golang backend with REST API and configuration management.
- [x] Configure PostgreSQL, migrations and database models.
- [x] Set up Docker Compose for local infrastructure.
- [x] Create a common blockchain adapter interface.
- [x] Implement Gno.land RPC adapter.
- [x] Implement Ethereum RPC adapter.
- [x] Implement Polygon adapter using shared EVM logic.
- [x] Fetch wallet balances, blocks and individual transactions.
- [x] Deploy an initial Gno realm on the hackathon testnet.
- [x] Initialize React and TypeScript frontend.
- [x] Configure GitHub Actions for basic build and test checks.

### Blockchain adapter architecture

```go
type ChainAdapter interface {
    GetBalance(ctx context.Context, address string) (Balance, error)
    GetTransaction(ctx context.Context, hash string) (Transaction, error)
    GetBlock(ctx context.Context, height uint64) (Block, error)
    GetLatestHeight(ctx context.Context) (uint64, error)
}
```

Every blockchain implements a common interface while maintaining its own network-specific behavior.

```mermaid
flowchart TD
    A[Go Backend] --> B[Common Chain Interface]
    B --> C[Gno Adapter]
    B --> D[Ethereum Adapter]
    B --> E[Polygon Adapter]
```

**End-of-day deliverable:** A running backend that communicates with three blockchain networks, stores data in PostgreSQL and has an initial Gno realm deployed on testnet.

---

## Day 2 — Multichain Portfolio & Blockchain Data Engine

**Objective:** Automatically collect, normalize, aggregate and display blockchain data.

### Technologies

Golang, PostgreSQL, Redis, GraphQL, Blockchain Indexing, Go Concurrency, React, Tailwind CSS, shadcn/ui, Recharts, CoinGecko API.

### Implementation checklist

- [x] Implement wallet watchlists and multiple wallet support.
- [x] Build Gno transaction indexer using RPC or GraphQL.
- [x] Integrate EVM transaction history through supported indexer APIs.
- [x] Implement concurrent blockchain data fetching.
- [x] Build unified transaction and asset data models.
- [x] Implement native and supported token balance aggregation.
- [x] Integrate token price API for supported mainnet assets.
- [x] Calculate portfolio distribution and transaction fees.
- [x] Store periodic portfolio snapshots.
- [x] Implement Redis caching and cache invalidation.
- [x] Build dashboard sidebar, navigation and overview.
- [x] Implement portfolio charts and transaction history UI.

### Data processing pipeline

```mermaid
flowchart TD
    A[Blockchain Data Sources: Gno.land, Ethereum, Polygon] --> B[Concurrent Data Indexer: Goroutines and Worker Pools]
    B --> C[Normalization Engine: Common Asset and Transaction Schemas]
    C --> D[Storage and Caching: PostgreSQL and Redis]
    D --> E[Portfolio Dashboard: React and Recharts]
```

### Dashboard target (illustrative data)

Total mainnet portfolio value: **$24,580.00**

| Network | Balance |
|---|---:|
| Ethereum | $18,400 |
| Polygon | $6,180 |
| Gno.land Testnet | 2,450 GNOT |

Include a historical portfolio chart with periodic balance snapshots.

**End-of-day deliverable:** A functional multichain portfolio dashboard using actual blockchain data rather than hardcoded mock values. Testnet tokens remain separate from real monetary valuations.

---

## Day 3 — Transaction Intelligence & Security Engine

**Objective:** Transform raw blockchain data into understandable transactions and actionable security information.

### Technologies

Golang, ABI Decoding, Gno Source Parsing, Static Analysis, Redis Streams, Event-Driven Architecture, Ethereum Logs, Transaction Receipts, Rule-Based Detection.

### Implementation checklist

- [x] Implement transaction decoding for supported Gno messages.
- [x] Implement Ethereum and Polygon ABI decoding.
- [x] Classify transfers, approvals and contract calls.
- [x] Detect failed transactions and extract available error information.
- [x] Build EVM token allowance discovery.
- [x] Detect unlimited and inactive token permissions.
- [x] Implement rule-based suspicious activity detection.
- [x] Fetch available Gno realm source code.
- [x] Implement basic contract source analysis.
- [x] Build Redis Streams event pipeline.
- [x] Implement incident creation and severity classification.
- [x] Create Transaction Intelligence and Security Center pages.

### Event-driven architecture

```mermaid
flowchart TD
    A[Blockchain Indexer] --> B[Redis Streams]
    B --> C[Transaction Decoder]
    B --> D[Security Analyzer]
    B --> E[Incident Detector]
    C --> F[Incident Registry]
    D --> F
    E --> F
```

### Initial security rules

| Rule | Detection |
|---|---|
| Unlimited allowance | Token approval grants effectively unrestricted spending |
| Dormant permission | Previously approved spender has no recent observed usage |
| Large outgoing transfer | Transfer exceeds user-defined threshold |
| Failed execution | Transaction or realm call fails |
| Unverified contract | Verified source code is unavailable |
| Low balance | Wallet balance falls below configured threshold |

These should be transparent risk indicators, not definitive declarations that a contract is malicious.

**End-of-day deliverable:** ChainLens automatically detects blockchain incidents, decodes supported transactions and displays security alerts without requiring AI.

---

## Day 4 — Agentic AI, RAG & MCP Infrastructure

**Objective:** Introduce evidence-backed blockchain intelligence and natural language interaction.

### Technologies

Python, FastAPI, Gemini API, Gemini Embeddings, pgvector, RAG, Agentic AI, MCP, gRPC, Protocol Buffers, Structured Outputs, Function Calling.

### Implementation checklist

- [x] Initialize Python AI microservice.
- [x] Define Protocol Buffer schemas.
- [x] Establish gRPC communication between Go and Python.
- [x] Integrate Gemini API with structured outputs.
- [x] Collect official Gno and supported protocol documentation.
- [x] Implement document chunking and embedding generation.
- [x] Store embeddings in PostgreSQL using pgvector.
- [x] Implement semantic retrieval and RAG pipeline.
- [x] Create shared blockchain tool registry.
- [x] Expose selected read-only blockchain tools through MCP.
- [x] Implement four specialized AI agent roles.
- [x] Build AI Copilot interface.
- [x] Connect incident detection with automated AI investigation.

### AI agent roles

| Agent | Responsibility |
|---|---|
| Investigator Agent | Diagnoses failed transactions and retrieves supporting evidence |
| Security Agent | Explains detected risks, permissions and contract behavior |
| Portfolio Agent | Interprets portfolio exposure, expenses and transaction categories |
| Automation Agent | Converts natural language into structured workflow proposals |

Use one underlying Gemini model with different instructions and tool permissions rather than four independently hosted AI systems.

### AI processing architecture

```mermaid
flowchart TD
    A[User Query or Detected Incident] --> B[AI Orchestrator]
    B --> C[Investigator]
    B --> D[Security]
    B --> E[Portfolio]
    B --> F[Automation]
    C --> G[Shared Tool Registry and MCP]
    D --> G
    E --> G
    F --> G
    G --> H[Go Backend via gRPC]
    G --> I[pgvector Knowledge Base]
```

**End-of-day deliverable:** A working AI copilot that can inspect real blockchain transactions, retrieve documentation, explain detected incidents and generate structured automation proposals.

---

## Day 5 — Gno.land Smart Contracts & Automation Engine

**Most important day for the hackathon.**

**Objective:** Implement the core decentralized functionality that distinguishes ChainLens from existing portfolio trackers and AI assistants.

### Technologies

Gno, GnoVM, Stateful Realms, Pure Packages, gnoclient, Wallet Integration, Golang, Redis Streams, Go Scheduler, Worker Pools, State Machines.

### Implementation checklist

- [x] Implement Gno Policy Registry Realm.
- [x] Implement Gno Execution Vault Realm.
- [x] Implement execution audit records.
- [x] Create reusable Gno automation SDK package.
- [x] Implement authorized recipients and spending limits.
- [x] Implement policy expiry, pause and cancellation.
- [x] Implement replay protection and execution frequency checks.
- [x] Implement vault deposits and authorized withdrawals.
- [x] Create Go keeper and scheduled job engine.
- [x] Connect AI-generated policies with validation logic.
- [x] Integrate wallet signing for policy authorization.
- [x] Build visual Automation Studio interface.
- [x] Deploy production-candidate realms on Gno testnet.
- [x] Test authorized and unauthorized executions.

### Smart contract components

| Component | Responsibility |
|---|---|
| Policy Registry | Store approved workflow conditions and restrictions |
| Execution Vault | Manage allocated funds and authorized transfers |
| Audit Registry | Maintain verifiable execution records |
| Automation SDK | Allow other Gno realms to integrate automation functionality |

For the seven-day version, the three stateful components can be implemented within one carefully structured realm if separate realms introduce unnecessary complexity.

### Automation workflows to implement

| Workflow | Trigger | Action |
|---|---|---|
| Recurring payment | Scheduled time | Transfer GNOT from authorized vault |
| Spending protection | Amount exceeds limit | Reject transaction |
| Low balance monitor | Balance below threshold | Send notification |
| Large transfer monitor | Transfer exceeds threshold | Generate incident alert |
| Emergency pause | User-authorized command | Pause vault execution |
| Failed transaction response | Transaction failure | Initiate AI investigation |

### Automation Studio concept

Example scheduled GNOT transfer configuration:

```json
{
  "action": "scheduled_transfer",
  "chain": "gno",
  "amount": 50,
  "frequency": "daily",
  "maxAmountPerExecution": 100
}
```

The dashboard should validate that the amount is positive and within the configured limit. Actual execution requires recipient authorization, wallet signing and on-chain validation.

**End-of-day deliverable:** A real Gno testnet smart contract that accepts user-approved automation policies, executes permitted transfers and rejects operations that violate those policies.

---

## Day 6 — Cross-Chain Tracking, Analytics & Real-Time Monitoring

**Objective:** Complete the remaining dashboard capabilities and introduce continuous background monitoring.

### Technologies

LI.FI API, Server-Sent Events, Telegram Bot API, Discord Webhooks, SQL Analytics, PostgreSQL, Redis Pub/Sub, Go Workers, Recharts, CSV Export, GraphQL.

### Implementation checklist

- [ ] Integrate supported bridge transaction status API.
- [ ] Implement cross-chain transaction lifecycle state machine.
- [ ] Build Bridge Tracker interface.
- [ ] Implement Telegram and Discord notifications.
- [ ] Implement real-time dashboard updates through SSE.
- [ ] Build customizable monitoring rules.
- [ ] Create Gno developer analytics dashboard.
- [ ] Calculate unique addresses and direct realm calls.
- [ ] Calculate monthly active addresses and transaction failure rates.
- [ ] Implement hackathon retention progress tracking.
- [ ] Implement basic transaction classification and expense reporting.
- [ ] Add CSV export functionality.
- [ ] Connect all dashboard modules to unified Action Center.

### Developer analytics dashboard

This feature specifically targets other Gno.land builders and Gnome Tavern participants.

Illustrative metrics:

| Metric | Example value | Month 6 target |
|---|---:|---:|
| Unique addresses | 68 | 100 |
| Direct transactions | 724 | 1,500 |
| Monthly active addresses | 32 | 50 |
| Successful calls | 98.4% | — |

Team-funded wallet exclusions, external adoption and community requirements need separate verification.

### Unified Action Center

| Source | Example action |
|---|---|
| Portfolio engine | Review unusually high transaction expenses |
| Security engine | Review unlimited token approval |
| Transaction Doctor | Investigate failed realm call |
| Bridge Tracker | Investigate delayed settlement |
| Automation engine | Review failed scheduled operation |
| Developer analytics | Investigate declining realm usage |

**End-of-day deliverable:** A feature-complete dashboard with blockchain monitoring, notifications, supported bridge tracking, developer analytics and a unified Action Center.

---

## Day 7 — System Integration, Testing, Deployment & Submission

**Objective:** Turn the individual modules into a reliable, demonstrable hackathon product.

### Technologies

Docker, Docker Compose, GitHub Actions, OpenTelemetry, Go Testing, Pytest, Gno Testing, Playwright, REST API Documentation, Cloud Deployment, Remotion (optional).

### Implementation checklist

- [ ] Complete frontend-backend-AI-contract integration.
- [ ] Implement structured logging and request tracing.
- [ ] Configure basic OpenTelemetry instrumentation.
- [ ] Test Go backend and blockchain adapters.
- [ ] Test AI structured outputs and evidence retrieval.
- [ ] Test Gno smart contract permissions and spending limits.
- [ ] Test duplicate execution and keeper retry scenarios.
- [ ] Test frontend end-to-end user journeys.
- [ ] Remove mock data from production-facing features.
- [ ] Deploy frontend, backend and AI service.
- [ ] Verify public Gno.land testnet deployment.
- [ ] Prepare architecture diagrams and API documentation.
- [ ] Complete public GitHub README.
- [ ] Record complete end-to-end demonstration.
- [ ] Prepare hackathon description and submit.

### Main end-to-end demo

1. Connect multiple blockchain wallet addresses.
2. Display automatically aggregated portfolio and transaction data.
3. Detect a failed Gno realm transaction.
4. AI agent investigates the failure using actual blockchain evidence.
5. User creates an automation policy through natural language.
6. User signs and authorizes the policy on Gno.land.
7. Keeper submits a permitted automated transaction.
8. Demonstrate rejection of a transaction violating the policy.
9. Display verifiable execution records and send a notification.

This is the most important demonstration because it connects nearly every major technology into a single working process.

**End-of-day deliverable:** A tested, publicly deployed ChainLens application, verified Gno testnet realms, public repository, documentation, demo video and hackathon submission.

---

## Overall project progress tracker

Check off individual tasks in the daily sections as implementation progresses.

| Phase | Completed | Total tasks |
|---|---:|---:|
| Day 1 — Foundation | 12 | 12 |
| Day 2 — Portfolio | 12 | 12 |
| Day 3 — Security | 12 | 12 |
| Day 4 — AI | 13 | 13 |
| Day 5 — Gno & Automation | 14 | 14 |
| Day 6 — Advanced Features | 0 | 13 |
| Day 7 — Deployment | 0 | 15 |
| **Total** | **63** | **91** |

## Complete technology stack by implementation day

| Technology | Introduced |
|---|---|
| Golang | Day 1 |
| Gno and GnoVM | Day 1 |
| PostgreSQL | Day 1 |
| Docker Compose | Day 1 |
| JSON-RPC | Day 1 |
| go-ethereum | Day 1 |
| gnoclient | Day 1 |
| React and TypeScript | Day 1 |
| GitHub Actions | Day 1 |
| GraphQL | Day 2 |
| Redis | Day 2 |
| Tailwind CSS and shadcn/ui | Day 2 |
| Recharts | Day 2 |
| CoinGecko API | Day 2 |
| ABI Decoding | Day 3 |
| Redis Streams | Day 3 |
| Static Analysis | Day 3 |
| Python and FastAPI | Day 4 |
| Gemini API | Day 4 |
| Vector Embeddings | Day 4 |
| pgvector | Day 4 |
| RAG | Day 4 |
| Agentic AI | Day 4 |
| MCP | Day 4 |
| gRPC and Protobuf | Day 4 |
| On-chain Policy Enforcement | Day 5 |
| Automated Keeper Service | Day 5 |
| Wallet Signing | Day 5 |
| LI.FI API | Day 6 |
| Server-Sent Events | Day 6 |
| Telegram Bot API | Day 6 |
| Discord Webhooks | Day 6 |
| OpenTelemetry | Day 7 |
| Playwright | Day 7 |
| Pytest | Day 7 |

## Development rules for these seven days

- **Use a monorepo:** Avoid managing separate repositories for every component.
- **Only two backend services:** Go core backend and Python AI microservice.
- **One database:** PostgreSQL with pgvector rather than a separate vector database.
- **One Redis instance:** Caching, event streaming and background jobs.
- **One LLM provider:** Gemini for reasoning, structured output and embeddings.
- **Three blockchain networks:** Gno.land, Ethereum and Polygon. The latter two can share an EVM adapter.
- **Gno-first execution:** External chains are primarily for monitoring; Gno handles actual automated execution.
- **No unnecessary infrastructure:** Avoid Kubernetes, Kafka, RabbitMQ and additional databases.
- **Test every day:** Day 7 is for integration testing, not discovering basic implementation failures.

## Priority if you fall behind

| Priority | Features |
|---|---|
| **P0 — Never compromise** | Gno deployment, automation realm, actual blockchain data, portfolio dashboard, transaction diagnosis, AI integration |
| **P1 — Strong differentiators** | Security monitoring, RAG, MCP, natural language workflows, developer analytics |
| **P2 — Can postpone** | Bridge tracking, advanced financial reporting, sophisticated multi-agent collaboration, extensive observability |

Seven days is an aggressive schedule for this many features, particularly for a solo developer. The plan assumes AI-assisted development, reuse of existing SDKs and narrowly scoped implementations rather than production-grade coverage of every blockchain protocol.

If development starts on December 7, 2026, the seven-day development cycle ends on December 13, leaving December 14–17 as a buffer before the December 18, 6:30 AM IST submission deadline.

**The final product should not merely demonstrate that you used 35 technologies. It should demonstrate that those technologies work together to solve a genuine blockchain problem.**
