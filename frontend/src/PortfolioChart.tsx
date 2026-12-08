import { Area, AreaChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import { date } from './data';
import type { Portfolio } from './data';

const money = new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD' });

export default function PortfolioChart({ snapshots }: { snapshots: Portfolio['snapshots'] }) {
  return <div className="chart" role="img" aria-label="Historical mainnet portfolio value in US dollars">
    <ResponsiveContainer width="100%" height="100%">
      <AreaChart data={snapshots.map((sample) => ({ ...sample, usd: Number(sample.total_usd) }))}>
        <CartesianGrid stroke="#354543" vertical={false} />
        <XAxis dataKey="time" tickFormatter={(value: string) => new Date(value).toLocaleDateString()} stroke="#aebeb7" />
        <YAxis width={74} tickFormatter={(value: number) => money.format(value)} stroke="#aebeb7" />
        <Tooltip labelFormatter={(value) => date(String(value))} formatter={(value) => [money.format(Number(value)), 'Mainnet value']}
          contentStyle={{ background: '#192322', borderColor: '#4d5c59' }} />
        <Area type="monotone" dataKey="usd" stroke="#b9f293" fill="#b9f293" fillOpacity={0.13} dot={{ r: 3 }} />
      </AreaChart>
    </ResponsiveContainer>
  </div>;
}
