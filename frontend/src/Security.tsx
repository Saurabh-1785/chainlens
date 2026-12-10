import { useCallback, useEffect, useState } from 'react';
import type { FormEvent } from 'react';
import { Button } from './ui/button';
import { date, message, network, networks, request, short, units, useResource, words } from './data';
import type { Activity, Incident, SourceFile } from './data';
import { loadWallets } from './Portfolio';

export function TransactionsPage() {
  const wallets = useResource(loadWallets, 12_000);
  const [wallet, setWallet] = useState('');
  const loadHistory = useCallback((signal: AbortSignal) =>
    request<Activity[]>('/history' + (wallet ? '?wallet=' + encodeURIComponent(wallet) : ''), { signal }), [wallet]);
  const history = useResource(loadHistory, 12_000);
  const [chain, setChain] = useState('gno');
  const [hash, setHash] = useState('');
  const [detail, setDetail] = useState<Activity>();
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  async function inspect(chain: string, hash: string) {
    setChain(chain);
    setHash(hash);
    setError('');
    setDetail(undefined);
    setBusy(true);
    try {
      setDetail(await request<Activity>('/intelligence/' + encodeURIComponent(chain) + '/' + encodeURIComponent(hash)));
    } catch (cause) {
      setError(message(cause));
    } finally {
      setBusy(false);
    }
  }

  useEffect(() => {
    function openLinkedTransaction() {
      const [, networkID, txHash] = window.location.hash.slice(1).split('/');
      if (networkID && txHash && networkID in networks && /^[0-9a-fx]+$/i.test(txHash)) {
        void inspect(networkID, txHash);
      }
    }
    openLinkedTransaction();
    window.addEventListener('hashchange', openLinkedTransaction);
    return () => window.removeEventListener('hashchange', openLinkedTransaction);
  }, []);

  return <>
    <header className="page-heading">
      <div><h1>Transaction Intelligence</h1><p>Inspect on-chain operations, fees, and available failure details.</p></div>
    </header>
    <section className="panel">
      <h2>Inspect a transaction</h2>
      <form className="inline-form inspect-form" onSubmit={(event) => { event.preventDefault(); void inspect(chain, hash.trim()); }}>
        <label>Network<select value={chain} onChange={(event) => setChain(event.target.value)}>
          {Object.entries(networks).map(([id, item]) => <option key={id} value={id}>{item.name}</option>)}
        </select></label>
        <label>Transaction hash<input value={hash} onChange={(event) => setHash(event.target.value)} required autoComplete="off" /></label>
        <Button type="submit" disabled={busy || !hash.trim()}>{busy ? 'Inspecting…' : 'Inspect'}</Button>
      </form>
      {error && <p className="error" role="alert">{error}</p>}
      {detail && <TransactionDetail item={detail} />}
    </section>
    <section className="panel">
      <header className="section-heading"><h2>Watchlist history</h2>
        <label>Wallet<select value={wallet} onChange={(event) => setWallet(event.target.value)}>
          <option value="">All wallets</option>
          {wallets.value?.map(({ wallet }) => <option key={wallet.id} value={String(wallet.id)}>
            {wallet.label || short(wallet.address)}
          </option>)}
        </select></label>
      </header>
      {history.error && <p className="error" role="alert">{history.error}</p>}
      {history.value?.length === 0 && <p className="muted">No indexed transactions for this selection.</p>}
      {!!history.value?.length && <div className="table-wrap"><table>
        <thead><tr><th>Transaction</th><th>Network</th><th>Operation</th><th>Status</th><th>Time</th></tr></thead>
        <tbody>{history.value.map((item) => <tr key={item.network + item.hash}>
          <td><Button variant="ghost" disabled={busy} className="numeric table-link" onClick={() => void inspect(item.network, item.hash)} title={item.hash}>{short(item.hash)}</Button></td>
          <td>{network(item.network).name}</td><td>{words(item.operations?.[0]?.kind ?? 'unknown')}</td>
          <td><span className={'tag ' + (item.status === 'failed' ? 'high' : '')}>{item.status}</span></td>
          <td>{date(item.time)}</td>
        </tr>)}</tbody>
      </table></div>}
    </section>
  </>;
}

function TransactionDetail({ item }: { item: Activity }) {
  const chain = network(item.network);
  return <div className="detail" aria-label="Transaction result">
    <div className="section-heading">
      <strong className="numeric">{item.hash}</strong>
      <span className={'tag ' + (item.status === 'failed' ? 'high' : '')}>{item.status}</span>
    </div>
    <dl className="detail-grid">
      <div><dt>Block</dt><dd>{item.block_height ?? 'Pending'}</dd></div>
      <div><dt>Time</dt><dd>{date(item.time)}</dd></div>
      <div><dt>Gas used</dt><dd>{item.gas_used ?? '—'}</dd></div>
      <div><dt>Network fee</dt><dd>{item.fee ? units(item.fee, chain.decimals) + ' ' + chain.symbol : '—'}</dd></div>
      {item.from && <div><dt>Sender</dt><dd className="numeric">{item.from}</dd></div>}
      {item.to && <div><dt>Recipient</dt><dd className="numeric">{item.to}</dd></div>}
    </dl>
    {item.status === 'failed' && <p className="error" role="status">{item.failure || 'Execution failed. The provider did not supply an error message.'}</p>}
    {item.unverified && <p className="muted">The indexer reports unverified source for this contract.</p>}
    <h3>Decoded operations</h3>
    <ul className="operations">{item.operations?.map((operation, i) => <li key={i}>
      <strong>{words(operation.kind)}</strong>{operation.method && <code>{operation.method}</code>}
      {operation.amount && <span className="numeric">
        {operation.denom === 'native' || operation.denom === 'ugnot'
          ? units(operation.amount, chain.decimals) + ' ' + chain.symbol
          : operation.amount + (operation.denom ? ' ' + operation.denom : ' base units')}
      </span>}
      {operation.contract && <small>Contract {operation.contract}</small>}
      {operation.to && <small>Recipient {operation.to}</small>}
      {operation.spender && <small>Spender {operation.spender}</small>}
    </li>)}</ul>
    {!item.operations?.length && <p className="muted">No supported operations returned.</p>}
  </div>;
}

const loadIncidents = (signal: AbortSignal) => request<Incident[]>('/security/incidents', { signal });

export function SecurityPage() {
  const alerts = useResource(loadIncidents, 8_000);
  const wallets = useResource(loadWallets, 8_000);
  const [severity, setSeverity] = useState('');
  const incidents = alerts.value?.filter((item) => !severity || item.severity === severity);
  const permissions = wallets.value?.flatMap(({ wallet, permissions }) =>
    (permissions ?? []).map((permission) => ({ wallet, permission })));
  return <>
    <header className="page-heading"><div><h1>Security Center</h1>
      <p>Review activity, wallet thresholds, and token permissions that triggered security rules.</p>
    </div></header>
    {(alerts.error || wallets.error) && <p className="error" role="alert">{alerts.error || wallets.error}</p>}
    <section className="panel">
      <header className="section-heading"><h2>Incidents</h2>
        <label>Severity<select value={severity} onChange={(event) => setSeverity(event.target.value)}>
          <option value="">All severities</option><option value="high">High</option>
          <option value="medium">Medium</option><option value="low">Low</option>
        </select></label>
      </header>
      {incidents?.length === 0 && <p className="muted">No incidents match this filter.</p>}
      {!!incidents?.length && <div className="table-wrap"><table>
        <thead><tr><th>Severity</th><th>Rule</th><th>Wallet</th><th>Evidence</th><th>Last seen</th></tr></thead>
        <tbody>{incidents.map((item) => {
          const wallet = wallets.value?.find(({ wallet }) => wallet.id === item.wallet_id)?.wallet;
          return <tr key={item.wallet_id + item.rule + item.subject}>
            <td><span className={'tag ' + item.severity}>{item.severity}</span></td>
            <td>{words(item.rule)}</td><td>{wallet?.label || (wallet ? short(wallet.address) : item.wallet_id)}</td>
            <td>{item.detail}<small title={item.subject}>{short(item.subject)}</small></td><td>{date(item.last_seen)}</td>
          </tr>;
        })}</tbody>
      </table></div>}
    </section>
    <section className="panel">
      <h2>Observed ERC-20 permissions</h2>
      <p className="muted">Dormant permissions have an active allowance and no direct use observed in indexed history in the last 30 days.</p>
      {permissions?.length === 0 && <p className="muted">No active permissions detected in the observed activity.</p>}
      {!!permissions?.length && <div className="table-wrap"><table>
        <thead><tr><th>Wallet</th><th>Token</th><th>Spender</th><th>Allowance</th><th>Observation</th></tr></thead>
        <tbody>{permissions.map(({ wallet, permission }) => <tr key={wallet.id + permission.token + permission.spender}>
          <td>{wallet.label || short(wallet.address)}<small>{network(wallet.network).name}</small></td>
          <td className="numeric" title={permission.token}>{short(permission.token)}</td>
          <td className="numeric" title={permission.spender}>{short(permission.spender)}</td>
          <td className="numeric" title={permission.amount}>{permission.unlimited ? 'Unlimited' : short(permission.amount)}</td>
          <td>{permission.stale ? 'Refresh pending' : permission.dormant ? 'Dormant' : 'Active'}</td>
        </tr>)}</tbody>
      </table></div>}
    </section>
    <RealmSource />
  </>;
}

function RealmSource() {
  const [path, setPath] = useState('');
  const [files, setFiles] = useState<SourceFile[]>([]);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  async function load(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError('');
    setFiles([]);
    setBusy(true);
    try {
      setFiles(await request<SourceFile[]>('/security/source?path=' + encodeURIComponent(path.trim())));
    } catch (cause) {
      setError(message(cause));
    } finally {
      setBusy(false);
    }
  }
  return <section className="panel">
    <h2>Gno realm source</h2>
    <form className="inline-form source-form" onSubmit={(event) => void load(event)}>
      <label>Realm path<input value={path} onChange={(event) => setPath(event.target.value)}
        placeholder="gno.land/r/namespace/realm" required spellCheck={false} /></label>
      <Button type="submit" disabled={busy || !path.trim()}>{busy ? 'Loading…' : 'Analyze source'}</Button>
    </form>
    {error && <p className="error" role="alert">{error}</p>}
    {files.map((file) => <details key={file.name} className="wallet-row">
      <summary><code>{file.name}</code><small>{file.findings.length ? file.findings.length + ' review notes' : 'No review notes'}</small></summary>
      {file.findings.length > 0 && <ul className="findings">{file.findings.map((finding) => <li key={finding}>{finding}</li>)}</ul>}
      {file.source && <pre>{file.source}</pre>}
    </details>)}
  </section>;
}
