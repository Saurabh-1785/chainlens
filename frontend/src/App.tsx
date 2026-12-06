import { useEffect, useRef, useState } from 'react';
import type { FormEvent } from 'react';

type Network = {
  id: string;
  name: string;
  chain_id: string;
  currency: string;
  testnet: boolean;
};
type Balance = { address: string; amount: string; currency: string; decimals: number };
type Lookup = 'height' | 'balances' | 'blocks' | 'transactions';

const lookups: Record<Lookup, { label: string; inputLabel: string }> = {
  height: { label: 'Latest height', inputLabel: '' },
  balances: { label: 'Native balance', inputLabel: 'Wallet address' },
  blocks: { label: 'Block', inputLabel: 'Block height' },
  transactions: { label: 'Transaction', inputLabel: 'Transaction hash' },
};

async function get<T>(path: string, signal: AbortSignal): Promise<T> {
  const response = await fetch('/api/v1' + path, { signal });
  if (!response.ok) {
    const body = await response.json().catch(() => null);
    throw new Error(body?.error || 'The API could not complete the request.');
  }
  return response.json();
}

function formatBalance(balance: Balance) {
  const { amount, decimals, currency } = balance;
  if (!decimals) return amount + ' ' + currency;
  const padded = amount.padStart(decimals + 1, '0');
  const integer = padded.slice(0, -decimals);
  const fraction = padded.slice(-decimals).replace(/0+$/, '');
  return (fraction ? integer + '.' + fraction : integer) + ' ' + currency;
}

export function App() {
  const [networks, setNetworks] = useState<Network[]>([]);
  const [networkID, setNetworkID] = useState('');
  const [lookup, setLookup] = useState<Lookup>('height');
  const [input, setInput] = useState('');
  const [networkError, setNetworkError] = useState('');
  const [error, setError] = useState('');
  const [result, setResult] = useState<{ data: object; lookup: Lookup } | null>(null);
  const [busy, setBusy] = useState(false);
  const activeRequest = useRef<AbortController | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    get<Network[]>('/chains', controller.signal)
      .then((chains) => {
        setNetworks(chains);
        setNetworkID(chains[0]?.id || '');
      })
      .catch(() => {
        if (!controller.signal.aborted) setNetworkError('Could not load networks. Check that the API is running and reload.');
      });
    return () => {
      controller.abort();
      activeRequest.current?.abort();
    };
  }, []);

  function clearResult() {
    activeRequest.current?.abort();
    setBusy(false);
    setError('');
    setResult(null);
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    clearResult();
    const controller = new AbortController();
    activeRequest.current = controller;
    setBusy(true);
    const suffix = lookup === 'height' ? '' : '/' + encodeURIComponent(input.trim());
    try {
      const data = await get<object>('/chains/' + networkID + '/' + lookup + suffix, controller.signal);
      if (!controller.signal.aborted) setResult({ data, lookup });
    } catch (cause) {
      if (!controller.signal.aborted) {
        setError(cause instanceof Error ? cause.message : 'The lookup failed.');
      }
    } finally {
      if (activeRequest.current === controller) {
        activeRequest.current = null;
        setBusy(false);
      }
    }
  }

  const network = networks.find(({ id }) => id === networkID);
  const selectedLookup = lookups[lookup];

  return (
    <main>
      <header className="site-header">
        <div className="brand"><span className="brand-mark" aria-hidden="true" />ChainLens</div>
        <span className="header-label">Chain Explorer</span>
      </header>
      <section className="hero">
        <h1>Explore a chain</h1>
        <p>Look up a native balance, block, or transaction across Gno.land, Ethereum, and Polygon.</p>
      </section>
      <section className="panel" aria-label="Blockchain lookup">
        <form onSubmit={submit}>
          <div className="fields">
            <label>
              Network
              <select value={networkID} onChange={(event) => {
                setNetworkID(event.target.value);
                setInput('');
                clearResult();
              }} disabled={!networks.length}>
                {!networks.length && <option>{networkError ? 'Unavailable' : 'Loading networks…'}</option>}
                {networks.map((item) => (
                  <option key={item.id} value={item.id}>{item.name}{item.testnet ? ' Testnet' : ''}</option>
                ))}
              </select>
            </label>
            <label>
              Lookup
              <select value={lookup} onChange={(event) => {
                setLookup(event.target.value as Lookup);
                setInput('');
                clearResult();
              }}>
                {Object.entries(lookups).map(([value, option]) => <option key={value} value={value}>{option.label}</option>)}
              </select>
            </label>
          </div>
          {lookup !== 'height' && (
            <label>
              {selectedLookup.inputLabel}
              <input
                value={input}
                onChange={(event) => {
                  setInput(event.target.value);
                  clearResult();
                }}
                inputMode={lookup === 'blocks' ? 'numeric' : 'text'}
                autoComplete="off"
                spellCheck={false}
                required
              />
            </label>
          )}
          <div className="form-footer">
            <button type="submit" disabled={!networkID || busy || (lookup !== 'height' && !input.trim())}>
              {busy ? 'Looking up…' : 'Look up'}
            </button>
            {network && <span className="chain-id">{network.chain_id} · {network.currency}</span>}
          </div>
        </form>
        {(networkError || error) && <p className="error" role="alert">{networkError || error}</p>}
      </section>
      <div aria-live="polite" aria-busy={busy}>
        {result && (
          <section className="panel result" aria-label="Lookup result">
            <h2>{lookups[result.lookup].label}</h2>
            {result.lookup === 'balances' && (
              <p className="amount">{formatBalance(result.data as Balance)}</p>
            )}
            <pre>{JSON.stringify(result.data, null, 2)}</pre>
          </section>
        )}
      </div>
    </main>
  );
}
