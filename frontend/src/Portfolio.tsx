import { lazy, Suspense, useState } from 'react';
import type { FormEvent } from 'react';
import { RefreshCw, Plus } from 'lucide-react';
import { Button } from './ui/button';
import { date, fetchOverview, message, mutate, network, networks, request, short, units, useResource } from './data';
import type { Asset, Wallet, WalletState } from './data';

export const loadWallets = (signal: AbortSignal) => request<WalletState[]>('/wallets', { signal });
const PortfolioChart = lazy(() => import('./PortfolioChart'));
const money = new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD' });

export function PortfolioPage() {
  const portfolio = useResource(fetchOverview, 12_000);
  const wallets = useResource(loadWallets, 8_000);
  const [notice, setNotice] = useState('');
  const [error, setError] = useState('');
  const [refreshing, setRefreshing] = useState(false);
  const view = portfolio.value;
  const mainnet = view?.assets.filter((asset) => !asset.testnet) ?? [];
  const testnet = view?.assets.filter((asset) => asset.testnet) ?? [];

  async function refresh() {
    setRefreshing(true);
    setError('');
    setNotice('');
    try {
      await mutate('/portfolio/refresh', 'POST', {});
      setNotice('Refresh queued. Results update automatically.');
      wallets.reload();
      portfolio.reload();
    } catch (cause) {
      setError(message(cause));
    } finally {
      setRefreshing(false);
    }
  }

  return (
    <>
      <header className="page-heading">
        <div><h1>Portfolio</h1><p>Track balances, allocation, and recent network fees across your watched wallets.</p></div>
        <Button variant="secondary" disabled={refreshing || !wallets.value?.length} onClick={() => void refresh()}>
          <RefreshCw size={16} aria-hidden="true" /> Refresh
        </Button>
      </header>
      {notice && <p role="status" className="status-copy">{notice}</p>}
      {(error || portfolio.error || wallets.error) && <p className="error" role="alert">{error || portfolio.error || wallets.error}</p>}
      {view && <section className="summary-grid" aria-label="Portfolio summary">
        <div className="panel metric">
          <span>Mainnet value</span><strong>{money.format(Number(view.total_usd))}</strong>
          {!view.complete && <small>Partial valuation · {view.pricing_issue || 'some balances or prices are pending'}</small>}
        </div>
        <div className="panel metric"><span>Watched wallets</span><strong>{wallets.value?.length ?? '—'}</strong></div>
        <div className="panel metric"><span>Fees in the latest activity window</span>
          {view.fees.length
            ? view.fees.map((fee) => <small key={fee.network}>{units(fee.amount, network(fee.network).decimals)} {network(fee.network).symbol}</small>)
            : <small>—</small>}
        </div>
      </section>}
      {view && <div className="portfolio-grid">
        <section className="panel">
          <h2>Portfolio history</h2>
          {view.snapshots.length ? <Suspense fallback={<p className="muted">Loading chart…</p>}>
            <PortfolioChart snapshots={view.snapshots} />
          </Suspense> : <p className="muted">History appears after the first complete mainnet valuation.</p>}
        </section>
        <AssetTable title="Mainnet holdings" assets={mainnet} valuation />
      </div>}
      {!!testnet.length && <AssetTable title="Testnet balances" assets={testnet} />}
      <section className="panel watchlist" aria-label="Wallet watchlist">
        <h2>Wallet watchlist</h2>
        <AddWallet onChange={() => { wallets.reload(); portfolio.reload(); }} />
        {wallets.value?.length === 0 && <p className="muted">Add a public wallet address to start tracking.</p>}
        {wallets.value?.map((item) => <WalletRow key={item.wallet.id} state={item}
          onChange={() => { wallets.reload(); portfolio.reload(); }} />)}
      </section>
    </>
  );
}

function AssetTable({ title, assets, valuation = false }: { title: string; assets: Asset[]; valuation?: boolean }) {
  return <section className="panel">
    <h2>{title}</h2>
    {!assets.length ? <p className="muted">No balances yet.</p> :
      <div className="table-wrap"><table>
        <thead><tr><th>Asset</th><th>Balance</th>{valuation && <><th>USD</th><th>Allocation</th></>}</tr></thead>
        <tbody>{assets.map((asset) => <tr key={asset.network + ':' + asset.contract}>
          <td><strong>{asset.symbol}</strong><small>{network(asset.network).name}</small></td>
          <td className="numeric">{units(asset.amount, asset.decimals)}</td>
          {valuation && <><td>{asset.value_usd === null ? '—' : money.format(Number(asset.value_usd))}</td>
            <td>{asset.share_percent === null ? '—' : <div className="allocation">
              <progress aria-label={asset.symbol + ' allocation'} max={100} value={Number(asset.share_percent)} />
              <span>{asset.share_percent}%</span>
            </div>}</td></>}
        </tr>)}</tbody>
      </table></div>}
  </section>;
}

function AddWallet({ onChange }: { onChange: () => void }) {
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  async function add(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const values = Object.fromEntries(new FormData(form));
    setError('');
    setBusy(true);
    try {
      await mutate<Wallet>('/wallets', 'POST', values);
      form.reset();
      onChange();
    } catch (cause) {
      setError(message(cause));
    } finally {
      setBusy(false);
    }
  }
  return <>
    <form className="inline-form" onSubmit={(event) => void add(event)}>
      <label>Network<select name="network">{Object.entries(networks).map(([id, item]) =>
        <option key={id} value={id}>{item.name}</option>)}</select></label>
      <label>Wallet address<input name="address" required autoComplete="off" spellCheck={false} /></label>
      <label>Label <span className="muted">(optional)</span><input name="label" maxLength={60} /></label>
      <Button type="submit" disabled={busy}><Plus size={16} aria-hidden="true" /> Add wallet</Button>
    </form>
    {error && <p className="error" role="alert">{error}</p>}
  </>;
}

function WalletRow({ state, onChange }: { state: WalletState; onChange: () => void }) {
  const wallet = state.wallet;
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const values = Object.fromEntries(new FormData(event.currentTarget));
    await action('PUT', values);
  }

  async function action(method: 'PUT' | 'DELETE', body?: object) {
    setError('');
    setBusy(true);
    try {
      await mutate('/wallets/' + wallet.id, method, body);
      onChange();
    } catch (cause) {
      setError(message(cause));
    } finally {
      setBusy(false);
    }
  }

  return (
    <details className="wallet-row">
      <summary>
        <span><strong>{wallet.label || network(wallet.network).name}</strong> <code title={wallet.address}>{short(wallet.address)}</code></span>
        <small>{date(state.updated_at) === '—' ? 'Awaiting first refresh' : date(state.updated_at)}</small>
      </summary>
      <p className="wallet-address numeric">{wallet.address}</p>
      {state.issues?.map((issue) => <p key={issue} className="muted">{issue}</p>)}
      <p className="muted">Thresholds use native base units. Leave a field blank to disable that rule.</p>
      <form className="inline-form" onSubmit={(event) => void save(event)}>
        <label>Label<input name="label" defaultValue={wallet.label} maxLength={60} /></label>
        <label>Low balance<input name="low_balance" inputMode="numeric" pattern="[0-9]*" defaultValue={wallet.low_balance} /></label>
        <label>Large transfer<input name="large_transfer" inputMode="numeric" pattern="[0-9]*" defaultValue={wallet.large_transfer} /></label>
        <Button type="submit" variant="secondary" disabled={busy}>Save</Button>
      </form>
      <Button type="button" variant="ghost" disabled={busy} onClick={() => void action('DELETE')}>Remove wallet</Button>
      {error && <p className="error" role="alert">{error}</p>}
    </details>
  );
}
