import { useCallback, useEffect, useState } from 'react';

export type Wallet = {
  id: number; network: string; chain_id: string; address: string; label: string;
  low_balance: string; large_transfer: string;
};
export type Permission = {
  token: string; spender: string; amount: string; approved_at: string;
  last_observed_use?: string; unlimited: boolean; dormant: boolean; stale?: boolean;
};
export type WalletState = {
  wallet: Wallet; updated_at: string; issues: string[] | null; permissions: Permission[] | null;
};
export type Asset = {
  network: string; chain_id: string; symbol: string; contract?: string; amount: string;
  decimals: number; testnet: boolean; value_usd: string | null; share_percent: string | null;
};
export type Portfolio = {
  total_usd: string; complete: boolean; pricing_issue?: string; assets: Asset[];
  snapshots: { time: string; total_usd: string }[];
  fees: { network: string; amount: string }[];
};
export type Operation = {
  kind: string; method?: string; contract?: string; from?: string; to?: string;
  amount?: string; denom?: string; spender?: string;
};
export type Activity = {
  hash: string; network: string; time: string; status: string; block_height: number | null;
  gas_used?: number; from?: string; to?: string; fee?: string; failure?: string;
  contract?: string; unverified?: boolean; operations: Operation[] | null;
};
export type Incident = {
  wallet_id: number; rule: string; subject: string; severity: string; detail: string;
  first_seen: string; last_seen: string;
};
export type SourceFile = { name: string; source: string; findings: string[] };
export const networks = {
  gno: { name: 'Gno.land', symbol: 'GNOT', decimals: 6 },
  ethereum: { name: 'Ethereum', symbol: 'ETH', decimals: 18 },
  polygon: { name: 'Polygon', symbol: 'POL', decimals: 18 },
} as const;

export function network(id: string) {
  return networks[id as keyof typeof networks] ?? { name: id, symbol: id, decimals: 0 };
}

export async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const response = await fetch('/api/v1' + path, options);
  if (!response.ok) {
    const body = await response.json().catch(() => null);
    throw new Error(body?.error || 'ChainLens could not complete the request.');
  }
  return response.status === 204 ? undefined as T : response.json();
}

export function mutate<T>(path: string, method: string, body?: object) {
  return request<T>(path, { method, headers: { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body) });
}

export async function fetchOverview(signal: AbortSignal): Promise<Portfolio> {
  const response = await request<{ data?: { portfolio: Portfolio }; errors?: { message: string }[] }>('/graphql', {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, signal,
    body: JSON.stringify({ query: `{
      portfolio {
        total_usd complete pricing_issue
        assets { network chain_id contract symbol amount decimals testnet value_usd share_percent }
        snapshots { time total_usd }
        fees { network amount }
      }
    }` }),
  });
  if (!response.data?.portfolio) throw new Error(response.errors?.[0]?.message || 'Portfolio unavailable.');
  return response.data.portfolio;
}

export function useResource<T>(load: (signal: AbortSignal) => Promise<T>, poll = 0) {
  const [value, setValue] = useState<T>();
  const [error, setError] = useState('');
  const [revision, setRevision] = useState(0);
  const reload = useCallback(() => setRevision((value) => value + 1), []);
  useEffect(() => {
    const controller = new AbortController();
    let busy = false;
    const read = async () => {
      if (busy) return;
      busy = true;
      try {
        const data = await load(controller.signal);
        if (!controller.signal.aborted) {
          setValue(data);
          setError('');
        }
      } catch (cause) {
        if (!controller.signal.aborted) setError(message(cause));
      } finally {
        busy = false;
      }
    };
    void read();
    const timer = poll ? window.setInterval(read, poll) : undefined;
    return () => {
      controller.abort();
      if (timer !== undefined) window.clearInterval(timer);
    };
  }, [load, poll, revision]);
  return { value, error, reload };
}

export function units(amount: string, decimals: number) {
  if (!decimals) return amount;
  const padded = amount.padStart(decimals + 1, '0');
  const fraction = padded.slice(-decimals).replace(/0+$/, '');
  return padded.slice(0, -decimals) + (fraction ? '.' + fraction : '');
}

export function message(error: unknown) {
  return error instanceof Error ? error.message : 'Request failed.';
}
export function date(value?: string) {
  return value && !value.startsWith('0001-') ? new Date(value).toLocaleString() : '—';
}
export function short(value: string) {
  return value.length > 24 ? `${value.slice(0, 9)}…${value.slice(-7)}` : value;
}
export function words(value: string) {
  return value.replaceAll('_', ' ');
}
