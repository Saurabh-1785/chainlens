import { useCallback, useEffect, useState } from 'react';
import type { FormEvent } from 'react';
import { date, message, mutate, networks, request, short, units, useResource, words } from './data';
import type { Incident } from './data';
import { Button } from './ui/button';

type Proposal = {
  recipient: string; amount_ugnot: string; max_ugnot: string; total_ugnot: string; interval_seconds: string; expires_at: string;
};
type Answer = {
  answer: string; mode: 'gemini' | 'evidence_only'; proposal?: Proposal;
  evidence?: { id: string; title: string; url?: string; excerpt?: string }[];
};
type Investigation = { id: number; rule: string; subject: string; state: string; result?: Answer };
const draftSlot = 'chainlens-automation-draft';
const investigations = (signal: AbortSignal) => request<Investigation[]>('/copilot/investigations', { signal });
const securityIncidents = (signal: AbortSignal) => request<Incident[]>('/security/incidents', { signal });
const roles = ['investigator', 'security', 'portfolio', 'automation'] as const;

export function CopilotPage() {
  const [role, setRole] = useState<(typeof roles)[number]>('investigator');
  const [question, setQuestion] = useState('');
  const [chain, setChain] = useState('gno');
  const [hash, setHash] = useState('');
  const [result, setResult] = useState<Answer>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const background = useResource(investigations, 8000);
  const takesHash = role !== 'automation';

  async function ask(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError('');
    setResult(undefined);
    setBusy(true);
    try {
      const tx = takesHash ? hash.trim() : '';
      setResult(await mutate<Answer>('/copilot', 'POST', { role, question, chain: tx ? chain : '', hash: tx }));
    } catch (failure) {
      setError(message(failure));
    } finally {
      setBusy(false);
    }
  }

  return <>
    <header className="page-heading">
      <div><h1>AI Copilot</h1><p>Ask about a transaction, a security finding, or your portfolio. Draft scheduled GNOT payments for review.</p></div>
    </header>
    <section className="panel">
      <form onSubmit={(event) => void ask(event)}>
        <label>Role<select value={role} onChange={(e) => setRole(e.target.value as typeof role)} disabled={busy}>
          {roles.map((item) => <option key={item} value={item}>{item[0].toUpperCase() + item.slice(1)}</option>)}
        </select></label>
        <label>Question<textarea value={question} onChange={(e) => setQuestion(e.target.value)} rows={4}
          maxLength={2000} disabled={busy} required /></label>
        {takesHash && <div className="fields">
          <label>Network<select value={chain} onChange={(e) => setChain(e.target.value)}>
            {Object.entries(networks).map(([key, item]) => <option key={key} value={key}>{item.name}</option>)}
          </select></label>
          <label>Transaction hash (optional)<input value={hash} onChange={(e) => setHash(e.target.value)} maxLength={100} /></label>
        </div>}
        <div><Button type="submit" disabled={busy || !question.trim()}>{busy ? 'Looking up evidence…' : 'Ask Copilot'}</Button></div>
      </form>
      {error && <p role="alert" className="error">{error}</p>}
      {result && <div className="detail" aria-live="polite"><AnswerView answer={result} /></div>}
    </section>
    <section className="panel">
      <h2>Automatic investigations</h2>
      {background.error && <p className="error" role="alert">{background.error}</p>}
      {background.value?.length === 0 && <p className="muted">No investigations have been queued.</p>}
      {background.value?.map((job) => <details className="wallet-row" key={job.id}>
        <summary><strong>{words(job.rule)}</strong> <code>{short(job.subject)}</code><small>{job.state}</small></summary>
        {job.result && <AnswerView answer={job.result} />}
      </details>)}
    </section>
  </>;
}

function AnswerView({ answer }: { answer: Answer }) {
  function handoff() {
    sessionStorage.setItem(draftSlot, JSON.stringify(answer.proposal));
    window.location.hash = 'automation';
  }
  return <>
    <p className="status-copy">{answer.mode === 'gemini' ? 'Gemini analysis' : 'Evidence only'}</p>
    <p className="answer-text">{answer.answer}</p>
    {answer.evidence?.length ? <ul className="evidence">
      {answer.evidence.map((item) => <li key={item.id}>
        {item.url && (/^https:\/\//.test(item.url) || /^\/#/.test(item.url))
          ? <a href={item.url}>{item.title}</a> : <strong>{item.title}</strong>}
        <small className="muted"> {item.id}</small>
        {item.excerpt && <p>{item.excerpt}</p>}
      </li>)}
    </ul> : null}
    {answer.proposal && <Button type="button" variant="secondary" onClick={handoff}>Review draft in Automation Studio</Button>}
  </>;
}

type Config = { realm: string; keeper: string; chain_id: string };
type Policy = Proposal & {
  id: string; owner: string; keeper: string; balance_ugnot: string; spent_ugnot: string;
  paused: boolean; cancelled: boolean; nonce: string; next_at: string;
};
type Audit = { nonce: string; amount_ugnot: string; time: string; height: string; keeper: string };
type Account = { address: string; chainId: string };
type Draft = Omit<Proposal, 'expires_at'> & { keeper: string; expiry: string };
type WalletResponse<T> = { code?: number; status: string; message?: string; data?: T };
type GnoCall = { caller: string; send: string; pkg_path: string; func: string; args: string[] };
type Wallet = {
  AddEstablish(name: string): Promise<WalletResponse<unknown>>;
  GetAccount(): Promise<WalletResponse<Account>>;
  DoContract(input: { messages: { type: '/vm.m_call'; value: GnoCall }[] }): Promise<WalletResponse<{ hash: string }>>;
};

const configResource = (signal: AbortSignal) => request<Config>('/automation/config', { signal });
function stamp(seconds: string) {
  const value = new Date(Number(seconds) * 1000);
  return Number.isFinite(value.getTime()) ? date(value.toISOString()) : seconds + ' Unix seconds';
}

function walletExtension(): Wallet {
  const wallet = (window as Window & { adena?: Wallet }).adena;
  if (!wallet) throw new Error('Install Adena to sign Gno transactions.');
  return wallet;
}
function requireSuccess<T>(reply: WalletResponse<T>) {
  if (reply.status !== 'success' || (reply.code !== undefined && reply.code !== 0)) {
    throw new Error(reply.message || 'Adena rejected the request.');
  }
  return reply.data;
}
function initialDraft(): Draft {
  const draft: Draft = { recipient: '', keeper: '', amount_ugnot: '', max_ugnot: '', total_ugnot: '', interval_seconds: '86400', expiry: '' };
  const raw = sessionStorage.getItem(draftSlot);
  if (raw) {
    try {
      const item: Proposal = JSON.parse(raw);
      const deadline = new Date(Number(item.expires_at) * 1000);
      if (Number.isFinite(deadline.getTime())) {
        deadline.setMinutes(deadline.getMinutes() - deadline.getTimezoneOffset());
        return { ...draft, recipient: item.recipient, amount_ugnot: item.amount_ugnot, max_ugnot: item.max_ugnot,
          total_ugnot: item.total_ugnot, interval_seconds: item.interval_seconds, expiry: deadline.toISOString().slice(0, 16) };
      }
    } catch {
      // A stale draft can be replaced with a new policy.
    }
  }
  return draft;
}

export function AutomationPage() {
  const config = useResource(configResource);
  const [pageAfter, setPageAfter] = useState('0');
  const fetchPolicies = useCallback((signal: AbortSignal) => request<Policy[]>('/automation/policies?after=' + pageAfter, { signal }), [pageAfter]);
  const policies = useResource(fetchPolicies, 8000);
  const alerts = useResource(securityIncidents, 12000);
  const [draft, setDraft] = useState(initialDraft);
  const [account, setAccount] = useState<Account>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const network = config.value;
  useEffect(() => { sessionStorage.removeItem(draftSlot); }, []);

  async function connect() {
    setError('');
    try {
      const wallet = walletExtension();
      requireSuccess(await wallet.AddEstablish('ChainLens'));
      const info = requireSuccess(await wallet.GetAccount());
      if (!info || info.chainId !== network?.chain_id) throw new Error('Select Onyx in Adena and reconnect.');
      setAccount(info);
      setDraft((prev) => ({ ...prev, keeper: prev.keeper || network.keeper || info.address }));
    } catch (failure) {
      setAccount(undefined);
      setError(message(failure));
    }
  }

  async function sign(action: string, args: string[], send = '') {
    if (!network?.realm || !account) throw new Error('Connect an Onyx wallet first.');
    const wallet = walletExtension();
    const signer = requireSuccess(await wallet.GetAccount());
    if (!signer || signer.address !== account.address || signer.chainId !== network.chain_id) {
      throw new Error('Adena account or network changed. Reconnect before signing.');
    }
    const result = requireSuccess(await wallet.DoContract({ messages: [{
      type: '/vm.m_call',
      value: { caller: signer.address, send, pkg_path: network.realm, func: action, args },
    }] }));
    if (!result?.hash) throw new Error('Adena did not return a transaction hash. Check the wallet history before retrying.');
    setNotice('Submitted transaction ' + result.hash);
    policies.reload();
  }

  async function action(run: () => Promise<void>) {
    setError('');
    setNotice('');
    setBusy(true);
    try {
      await run();
    } catch (failure) {
      setError(message(failure));
    } finally {
      setBusy(false);
    }
  }

  function authorize(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    void action(async () => {
      const { expiry, ...input } = draft;
      const expires = Math.floor(new Date(expiry).getTime() / 1000);
      if (!Number.isFinite(expires)) throw new Error('Select a valid expiration date.');
      const tx = await mutate<{ realm: string; function: string; args: string[] }>('/automation/validate', 'POST', {
        ...input, expires_at: String(expires),
      });
      if (tx.realm !== network?.realm || tx.function !== 'Authorize') throw new Error('Unexpected policy authorization response.');
      await sign(tx.function, tx.args);
    });
  }
  function field(name: keyof Draft, label: string, type = 'text') {
    return <label key={name}>{label}<input type={type} value={draft[name]}
      inputMode={name.includes('ugnot') || name === 'interval_seconds' ? 'numeric' : undefined}
      pattern={name.includes('ugnot') || name === 'interval_seconds' ? '[0-9]+' : undefined}
      onChange={(event) => setDraft((prev) => ({ ...prev, [name]: event.target.value }))} required /></label>;
  }

  return <>
    <header className="page-heading"><div><h1>Automation Studio</h1>
      <p>Authorize fixed GNOT payments, manage vault balances, and inspect the published execution records.</p></div>
      <Button variant="secondary" disabled={!network?.realm || busy} onClick={() => void connect()}>
        {account ? short(account.address) : 'Connect Adena'}
      </Button>
    </header>
    {(error || config.error || policies.error) && <p className="error" role="alert">{error || config.error || policies.error}</p>}
    {notice && <p className="status-copy numeric" role="status">{notice}</p>}
    <section className="panel">
      <h2>Scheduled payment</h2>
      <p className="muted">Amounts use ugnot. The first payment becomes due once the policy is authorized and funded.</p>
      <form onSubmit={authorize}>
        <div className="fields">{field('recipient', 'Recipient')}{field('keeper', 'Keeper address')}</div>
        <div className="fields">{field('amount_ugnot', 'Payment amount')}{field('max_ugnot', 'Per-execution limit')}</div>
        <div className="fields">{field('total_ugnot', 'Lifetime limit')}{field('interval_seconds', 'Interval in seconds')}</div>
        {field('expiry', 'Expires', 'datetime-local')}
        <div><Button type="submit" disabled={!account || busy || !network?.realm}>Authorize in Adena</Button></div>
      </form>
    </section>
    <section className="panel">
      <h2>On-chain policies</h2>
      {policies.value?.length === 0 && <p className="muted">No policies on this page.</p>}
      {policies.value?.map((policy) => <PolicyRow key={policy.id} policy={policy} account={account} busy={busy}
        run={(fn, args, send) => void action(() => sign(fn, args, send))} />)}
      <div className="workflow-actions">
        {pageAfter !== '0' && <Button variant="secondary" onClick={() => setPageAfter('0')}>First page</Button>}
        {(policies.value?.length ?? 0) >= 32 && <Button variant="secondary" onClick={() => setPageAfter(policies.value!.at(-1)!.id)}>Next page</Button>}
      </div>
    </section>
    <section className="panel">
      <h2>Watchlist notifications</h2>
      <p className="muted">Balance and transfer thresholds are managed in the portfolio watchlist.</p>
      {alerts.value?.filter((i) => ['low_balance', 'large_transfer', 'failed_execution'].includes(i.rule)).slice(0, 12)
        .map((item) => <p key={item.wallet_id + item.rule + item.subject}><strong>{words(item.rule)}</strong> · {item.detail}</p>)}
      <a href="#security">Open Security Center</a>
    </section>
  </>;
}

function PolicyRow({ policy, account, busy, run }: {
  policy: Policy; account?: Account; busy: boolean; run: (action: string, args: string[], send?: string) => void;
}) {
  const [audit, setAudit] = useState<Audit[]>();
  const [error, setError] = useState('');
  const [offset, setOffset] = useState(0);
  const [cancel, setCancel] = useState(false);
  const owned = account?.address === policy.owner;
  const due = !policy.paused && !policy.cancelled && Number(policy.expires_at) > Date.now() / 1000 &&
    Number(policy.next_at) <= Date.now() / 1000 && BigInt(policy.balance_ugnot) >= BigInt(policy.amount_ugnot);

  async function readAudit(start: number) {
    setError('');
    try {
      setAudit(await request<Audit[]>(`/automation/policies/${policy.id}/audit?after=${start}`));
      setOffset(start);
    } catch (failure) {
      setError(message(failure));
    }
  }

  function transfer(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    const amount = String(data.get('ugnot'));
    const intent = (event.nativeEvent as SubmitEvent).submitter?.getAttribute('value');
    if (!/^[0-9]+$/.test(amount) || BigInt(amount) < 1n || BigInt(amount) > 9223372036854775807n) {
      setError('Enter a positive ugnot amount.');
      return;
    }
    setError('');
    if (intent === 'withdraw') run('Withdraw', [policy.id, amount]);
    if (intent === 'deposit') run('Deposit', [policy.id], amount + 'ugnot');
  }

  return <details className="wallet-row">
    <summary><strong>Policy {policy.id}</strong> <small>{units(policy.amount_ugnot, 6)} GNOT · {policy.cancelled ? 'Cancelled' : policy.paused ? 'Paused' : Number(policy.expires_at) <= Date.now() / 1000 ? 'Expired' : 'Active'}</small></summary>
    <dl className="detail-grid">
      <div><dt>Owner</dt><dd className="numeric">{policy.owner}</dd></div>
      <div><dt>Recipient</dt><dd className="numeric">{policy.recipient}</dd></div>
      <div><dt>Keeper</dt><dd className="numeric">{policy.keeper}</dd></div>
      <div><dt>Vault balance</dt><dd>{units(policy.balance_ugnot, 6)} GNOT</dd></div>
      <div><dt>Lifetime spend</dt><dd>{units(policy.spent_ugnot, 6)} / {units(policy.total_ugnot, 6)} GNOT</dd></div>
      <div><dt>Per-execution limit</dt><dd>{units(policy.max_ugnot, 6)} GNOT</dd></div>
      <div><dt>Next scheduled time</dt><dd>{stamp(policy.next_at)}</dd></div>
      <div><dt>Expiration</dt><dd>{stamp(policy.expires_at)}</dd></div>
    </dl>
    {owned && <form className="workflow-actions" onSubmit={transfer}>
      <label>Vault amount in ugnot<input name="ugnot" inputMode="numeric" pattern="[0-9]+" required /></label>
      <Button type="submit" value="deposit" disabled={busy || policy.cancelled}>Deposit</Button>
      <Button type="submit" value="withdraw" variant="secondary" disabled={busy}>Withdraw</Button>
    </form>}
    <div className="workflow-actions">
      {owned && !policy.cancelled && <>
        <Button variant="secondary" disabled={busy} onClick={() => run('SetPaused', [policy.id, String(!policy.paused)])}>
          {policy.paused ? 'Resume' : 'Pause'}
        </Button>
        <Button variant="ghost" disabled={busy} onClick={() => cancel ? run('Cancel', [policy.id]) : setCancel(true)}>
          {cancel ? 'Confirm cancellation in Adena' : 'Cancel policy'}
        </Button>
      </>}
      {account?.address === policy.keeper && <Button variant="secondary" disabled={busy || !due}
        onClick={() => run('Execute', [policy.id, policy.nonce])}>Execute due payment</Button>}
      <Button variant="secondary" onClick={() => void readAudit(0)}>Read execution audit</Button>
    </div>
    {error && <p className="error" role="alert">{error}</p>}
    {audit && <ul className="evidence">
      {!audit.length && <li>No recorded executions on this page.</li>}
      {audit.map((item) => <li key={item.nonce}>Payment {item.nonce} · {units(item.amount_ugnot, 6)} GNOT · Block {item.height} · {stamp(item.time)}</li>)}
    </ul>}
    {audit?.length === 32 && <Button variant="ghost" onClick={() => void readAudit(offset + 32)}>More executions</Button>}
  </details>;
}
