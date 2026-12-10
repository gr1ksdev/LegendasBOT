import { useEffect, useMemo, useState } from 'react';
import { FlaskConical, LayoutDashboard, MonitorSmartphone, UserRound } from 'lucide-react';

import { AdminDashboard } from './components/AdminDashboard';
import { ChannelStudio } from './components/ChannelStudio';
import { MyChannels } from './components/MyChannels';
import type { BroadcastJob, ChannelDetail } from './data/mock';
import { detailFor, initialBroadcasts, initialChannels, mockUsers } from './data/mock';

type Route =
  | { view: 'admin' }
  | { view: 'channels' }
  | { view: 'studio'; channelId: number };

function parseRoute(): Route {
  const hash = window.location.hash.replace(/^#/, '');
  if (hash.startsWith('/admin')) return { view: 'admin' };
  const match = hash.match(/^\/channel\/(-?\d+)/);
  if (match) return { view: 'studio', channelId: Number(match[1]) };
  return { view: 'channels' };
}

export default function App() {
  const [route, setRoute] = useState<Route>(() => parseRoute());
  const [channels, setChannels] = useState(initialChannels);
  const [details, setDetails] = useState<Record<number, ChannelDetail>>(() =>
    Object.fromEntries(initialChannels.map((c) => [c.channelId, detailFor(c)])),
  );
  const [broadcasts, setBroadcasts] = useState<BroadcastJob[]>(initialBroadcasts);

  useEffect(() => {
    const onHash = () => setRoute(parseRoute());
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, []);

  const go = (hash: string) => {
    window.location.hash = hash;
  };

  const activeDetail = useMemo(
    () => (route.view === 'studio' ? details[route.channelId] : undefined),
    [route, details],
  );

  const segClass = (active: boolean) =>
    `inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-sm ${
      active ? 'bg-emerald-600 text-white' : 'text-slate-300 hover:bg-slate-800'
    }`;

  return (
    <main className="min-h-screen bg-[#0b1220] text-slate-100">
      <div className="mx-auto w-full max-w-6xl px-4 py-5 sm:px-6">
        <header className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <p className="text-lg font-semibold tracking-tight text-slate-50">LegendasBOT</p>
            <p className="flex items-center gap-1.5 text-sm text-amber-400">
              <FlaskConical className="h-4 w-4" /> Protótipo — dados fictícios, sem integração com a API
            </p>
          </div>

          <nav className="flex flex-wrap gap-1 rounded-xl border border-slate-800 bg-[#111a2e] p-1" aria-label="Dashboards">
            <button type="button" onClick={() => go('/admin')} className={segClass(route.view === 'admin')}>
              <LayoutDashboard className="h-4 w-4" /> Admin
            </button>
            <button type="button" onClick={() => go('/channels')} className={segClass(route.view === 'channels')}>
              <MonitorSmartphone className="h-4 w-4" /> Meus canais
            </button>
            <button
              type="button"
              onClick={() => go(`/channel/${channels[0].channelId}`)}
              className={segClass(route.view === 'studio')}
            >
              <UserRound className="h-4 w-4" /> Studio do canal
            </button>
          </nav>
        </header>

        <div className="mt-6">
          {route.view === 'admin' && (
            <AdminDashboard users={mockUsers} channels={channels} broadcasts={broadcasts} setBroadcasts={setBroadcasts} />
          )}

          {route.view === 'channels' && (
            <MyChannels channels={channels} onOpen={(id) => go(`/channel/${id}`)} />
          )}

          {route.view === 'studio' && activeDetail && (
            <ChannelStudio
              key={activeDetail.channelId}
              detail={activeDetail}
              onBack={() => go('/channels')}
              onChange={(next) => setDetails((prev) => ({ ...prev, [next.channelId]: next }))}
            />
          )}
        </div>
      </div>
    </main>
  );
}
