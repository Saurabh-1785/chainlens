import { Activity as ActivityIcon, Compass, LayoutDashboard, Shield, Sparkles, Workflow } from 'lucide-react';
import { useEffect, useState } from 'react';
import { Explorer } from './App';
import { PortfolioPage } from './Portfolio';
import { SecurityPage, TransactionsPage } from './Security';
import { AutomationPage, CopilotPage } from './Workflows';

const links = [
  { id: 'portfolio', label: 'Portfolio', icon: LayoutDashboard },
  { id: 'transactions', label: 'Transactions', icon: ActivityIcon },
  { id: 'security', label: 'Security Center', icon: Shield },
  { id: 'copilot', label: 'AI Copilot', icon: Sparkles },
  { id: 'automation', label: 'Automation Studio', icon: Workflow },
  { id: 'explorer', label: 'Chain Explorer', icon: Compass },
] as const;

function currentPage() {
  const page = window.location.hash.slice(1).split('/')[0];
  return links.find(({ id }) => id === page)?.id ?? 'portfolio';
}

export function Dashboard() {
  const [page, setPage] = useState(currentPage);
  useEffect(() => {
    const update = () => setPage(currentPage());
    window.addEventListener('hashchange', update);
    return () => window.removeEventListener('hashchange', update);
  }, []);
  return (
    <div className="layout">
      <aside className="sidebar">
        <a className="brand" href="#portfolio"><span className="brand-mark" aria-hidden="true" />ChainLens</a>
        <nav aria-label="Dashboard">
          {links.map(({ id, label, icon: Icon }) => (
            <a key={id} href={'#' + id} aria-current={id === page ? 'page' : undefined}>
              <Icon size={17} aria-hidden="true" /><span>{label}</span>
            </a>
          ))}
        </nav>
      </aside>
      <main className="workspace">
        {page === 'portfolio' && <PortfolioPage />}
        {page === 'transactions' && <TransactionsPage />}
        {page === 'security' && <SecurityPage />}
        {page === 'copilot' && <CopilotPage />}
        {page === 'automation' && <AutomationPage />}
        {page === 'explorer' && <Explorer />}
      </main>
    </div>
  );
}
