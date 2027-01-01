import { useEffect, useState, useCallback, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import {
  Activity, Server, Layers, MessageSquare, Clock, ChevronRight, LayoutGrid, List,
} from 'lucide-react';
import { StatCard, Badge, Button, EmptyState } from '@/components/ui';
import { getStatus, type SystemStatus } from '@/api/status';
import TrafficCard from './TrafficCard';
import { listProjects, type ProjectSummary } from '@/api/projects';
import { externalPages, listSessions, type Session } from '@/api/sessions';
import { useMobileRecentSessions } from '@/hooks/useMobileRecentSessions';
import { formatUptime, formatTime } from '@/lib/utils';

const MAX_ITEMS = 4;

type RecentSession = Pick<Session, 'id' | 'name' | 'updated_at' | 'active' | 'live' | 'busy' | 'last_message' | 'desktop_project' | 'status_unknown'> & { project: string };

export default function Dashboard({ mobile = false }: { mobile?: boolean }) {
  const { t } = useTranslation();
  const [status, setStatus] = useState<SystemStatus | null>(null);
  const [projects, setProjects] = useState<ProjectSummary[]>([]);
  const [recentSessions, setRecentSessions] = useState<RecentSession[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const fetching = useRef(false);
  const cached = useRef(new Map<string, RecentSession[]>());
  const mobileSessions = useMobileRecentSessions(mobile);
  const [listView, setListView] = useState(() => localStorage.getItem('npc.recent.layout') === 'list');
  const chooseLayout = (list:boolean) => {
    setListView(list);
    localStorage.setItem('npc.recent.layout', list ? 'list' : 'grid');
  };

  const fetchData = useCallback(async () => {
    if (fetching.current) return;
    fetching.current = true;
    try {
      setLoading(true);
      setError('');
      const [s, p] = await Promise.all([getStatus(), listProjects(false, mobile)]);
      setStatus(s);
      const projs = p.projects || [];
      setProjects(projs);
      if (mobile) return;

      const publish = () => {
        const rows = projs.flatMap(p => cached.current.get(p.name) ?? []);
        rows.sort((a,b) => Number(!!b.busy) - Number(!!a.busy) ||
          (Date.parse(b.updated_at) || 0) - (Date.parse(a.updated_at) || 0));
        setRecentSessions(rows.filter((row,i) => row.busy || i < MAX_ITEMS));
      };
      const sessResults = await Promise.allSettled(projs.map(async (project) => {
        if (project.external_sessions) {
          const threads = new Map<string,RecentSession>();
          for await (const page of externalPages(project.name)) {
            for (const thread of page.sessions) threads.set(thread.id, {
            project: project.name, id: thread.id, name: thread.name,
            updated_at: thread.updated_at ? new Date(thread.updated_at * 1000).toISOString() : '',
            active: false, live: false, busy: thread.busy, status_unknown:thread.status_unknown, last_message: null,
            });
            if (!cached.current.has(project.name) && threads.size) {
              cached.current.set(project.name,[...threads.values()]);
              publish();
            }
          }
          cached.current.set(project.name,[...threads.values()]);
          return;
        }
        const page = await listSessions(project.name);
        cached.current.set(project.name,(page.sessions || []).map(session => ({ ...session, project: project.name })));
      }));
      publish();
      const failed = sessResults.find(result => result.status === 'rejected');
      if (failed?.status === 'rejected') setError(failed.reason.message);
    } catch (e: any) {
      setError(e.message);
    } finally {
      fetching.current = false;
      setLoading(false);
    }
  }, [mobile]);

  useEffect(() => {
    fetchData();
    const handler = () => fetchData();
    const timer = setInterval(() => { if (!document.hidden) void fetchData(); }, 30000);
    window.addEventListener('cc:refresh', handler);
    window.addEventListener('focus', handler);
    return () => {
      clearInterval(timer);
      window.removeEventListener('cc:refresh', handler);
      window.removeEventListener('focus', handler);
    };
  }, [fetchData]);

  if (!mobile && loading && !status) {
    return <div className="flex items-center justify-center h-64 text-gray-400"><Activity className="animate-pulse" size={24} /></div>;
  }

  if (!mobile && error && !status) {
    return <div className="text-center py-16 text-red-500">{error}</div>;
  }

  const rows = mobile ? mobileSessions.sessions : recentSessions;
  const sessionsLoading = mobile ? mobileSessions.loading : loading;
  const sessionError = mobile ? mobileSessions.error : error;
  return (
    <div className="space-y-8 animate-fade-in ">
      {/* Stats */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
        <TrafficCard />
        <StatCard label={t('dashboard.uptime')} value={status ? formatUptime(status.uptime_seconds) : '-'} />
        <StatCard label={t('dashboard.platforms')} value={status?.connected_platforms?.length ?? 0} />
        <StatCard label={t('dashboard.projects')} value={projects.length} />
      </div>

      {!mobile && <section>
        <div className="flex items-center justify-between mb-3">
          <h3 className="text-sm font-semibold text-gray-900 dark:text-white flex items-center gap-1.5">
            <Server size={14} className="text-gray-400" />
            {t('nav.projects')}
          </h3>
          <Link to="/projects" className="text-xs text-accent hover:underline flex items-center gap-0.5">
            {t('common.viewAll')} <ChevronRight size={12} />
          </Link>
        </div>
        {projects.length === 0 ? (
          <div className="rounded-xl border border-gray-200/80 dark:border-white/[0.06] bg-white dark:bg-white/[0.02] p-8">
            <EmptyState message={t('projects.noProjects')} icon={Layers} />
          </div>
        ) : (
          <div className="grid grid-cols-2 md:grid-cols-3 xl:grid-cols-4 gap-3">
            {projects.slice(0, MAX_ITEMS).map((p) => (
              <Link
                key={p.name}
                to={`/chat/${p.name}`}
                className="block p-4 rounded-xl border border-gray-200/80 dark:border-white/[0.06] bg-white dark:bg-white/[0.02] hover:border-accent/40 hover:shadow-md hover:shadow-accent/5 transition-all"
              >
                <div className="flex items-center gap-2.5 mb-3">
                  <div className="w-8 h-8 rounded-lg bg-accent/10 flex items-center justify-center shrink-0">
                    <Server size={14} className="text-accent" />
                  </div>
                  <div className="min-w-0 flex-1">
                    <p className="text-sm font-semibold text-gray-900 dark:text-white truncate">{p.name}</p>
                    <p className="text-xs text-gray-400 font-mono">{p.agent_type}</p>
                  </div>
                </div>
                <div className="flex flex-wrap gap-1 mb-2">
                  {p.platforms?.slice(0, 3).map((pl) => (
                    <Badge key={pl} className="text-xs">{pl}</Badge>
                  ))}
                  {(p.platforms?.length ?? 0) > 3 && (
                    <Badge className="text-xs">+{p.platforms!.length - 3}</Badge>
                  )}
                </div>
                <p className="text-xs text-gray-400">{p.sessions_count} sessions</p>
              </Link>
            ))}
          </div>
        )}
      </section>}

      {/* Recent Sessions */}
      <section>
        <div className="flex items-center justify-between mb-3">
          <h3 className="text-sm font-semibold text-gray-900 dark:text-white flex items-center gap-1.5">
            <MessageSquare size={14} className="text-gray-400" />
            {t('dashboard.recentSessions')}
          </h3>
          <div className="flex items-center gap-2">
           <div role="group" aria-label={t('dashboard.recentSessions')} className="flex rounded-lg p-0.5 bg-gray-100 dark:bg-white/5">
            {[false,true].map(list=>{
              const Icon=list ? List : LayoutGrid;
              const label=t(list ? 'dashboard.listLayout' : 'dashboard.gridLayout');
              return <button key={label} type="button" aria-label={label} title={label} aria-pressed={listView===list}
                className={'grid size-9 place-items-center rounded-md '+(listView===list ? 'bg-white text-emerald-700 shadow-sm dark:bg-gray-800 dark:text-accent' : 'text-gray-500 dark:text-gray-400')}
                onClick={()=>chooseLayout(list)}><Icon size={17} /></button>;
            })}
           </div>
          <Link to="/chat" className="text-xs text-accent hover:underline flex items-center gap-0.5">
            {t('common.viewAll')} <ChevronRight size={12} />
          </Link>
          </div>
        </div>
        {sessionError && <p role="alert" className="text-xs text-amber-600">{sessionError}</p>}
        {mobile && mobileSessions.partial && <p role="status" className="text-xs text-amber-600">{t('dashboard.recentPartial')}</p>}
        {mobile && mobileSessions.refreshing && rows.length>0 && <p className="mb-2 text-xs text-gray-500" role="status">{t('dashboard.syncHistory')}</p>}
        {(sessionsLoading || (mobile && mobileSessions.refreshing)) && !rows.length ? (
          <div className="rounded-xl border border-gray-200/80 dark:border-white/[0.06] bg-white dark:bg-white/[0.02] p-8">
            <p className="text-xs text-gray-400 text-center">{t('sessions.loading')}</p>
          </div>
        ) : rows.length === 0 ? (
          <div className="rounded-xl border border-gray-200/80 dark:border-white/[0.06] bg-white dark:bg-white/[0.02] p-8">
            <p className="text-xs text-gray-400 text-center">{t('sessions.noSessions')}</p>
          </div>
        ) : (
          <div className={listView ? 'divide-y divide-gray-200 overflow-hidden rounded-xl border border-gray-200 bg-white dark:border-white/10 dark:divide-white/10 dark:bg-white/[0.02]' : 'grid grid-cols-2 md:grid-cols-3 xl:grid-cols-4 gap-3'}>
            {rows.map((sess) => (
              <Link
                key={`${sess.project}-${sess.id}`}
                to={`/chat/${encodeURIComponent(sess.project)}/${encodeURIComponent(sess.id)}`}
                className={listView ? 'grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1.5 px-3.5 py-3 hover:bg-gray-50 dark:hover:bg-white/5' :
                  'block min-w-0 p-4 rounded-xl border border-gray-200/80 dark:border-white/[0.06] bg-white dark:bg-white/[0.02] hover:border-accent/40 hover:shadow-md hover:shadow-accent/5 transition-all'}
              >
                <div className={'flex items-center gap-2.5 min-w-0 '+(listView?'':'mb-3')}>
                  <div className={`w-2 h-2 rounded-full shrink-0 ${sess.busy ? 'bg-sky-400 animate-pulse' : sess.status_unknown ? 'bg-amber-500' : sess.active || sess.live ? 'bg-green-400' : 'bg-gray-300 dark:bg-gray-600'}`} />
                  <p title={sess.name} className={'text-sm font-medium text-gray-900 dark:text-white ' + (listView ? 'line-clamp-2 break-words' : 'truncate')}>
                    {sess.name || sess.id}
                  </p>
                </div>
                <div className={listView?'contents':'mb-2 flex flex-wrap gap-1'}>
                  <div className={listView?'col-start-1 row-start-2 flex min-w-0 items-center gap-1.5 pl-4':'contents'}>
                  <Badge className="text-xs">{sess.project}</Badge>
                  {sess.desktop_project && <span title={sess.desktop_project} className="truncate max-w-full text-xs text-gray-500 dark:text-gray-400">{sess.desktop_project}</span>}
                  </div>
                  <Badge variant={sess.busy ? 'info' : sess.active || sess.live ? 'success' : 'default'} className={listView?'col-start-2 row-start-1 justify-self-end text-xs':'text-xs'}>
                    {sess.busy ? t('chat.turnRunning') : sess.status_unknown ? t('chat.turnUnknown') : sess.active || sess.live ? t('sessions.active') : t('chat.turnIdle', { defaultValue: 'Idle' })}
                  </Badge>
                </div>
                {!listView && sess.last_message && (
                  <p className="text-xs text-gray-400 truncate mb-2">
                    {sess.last_message.content.slice(0, 60)}
                  </p>
                )}
                <div className={'flex items-center gap-1 text-xs text-gray-400 '+(listView?'col-start-2 row-start-2 justify-self-end':'')}>
                  <Clock size={10} />
                  {sess.updated_at ? formatTime(sess.updated_at) : "—"}
                </div>
              </Link>
            ))}
          </div>
        )}
        {mobile && (mobileSessions.cursor || mobileSessions.error || mobileSessions.partial) && (
          <div ref={mobileSessions.footer} className="mt-4 flex justify-center">
            <Button variant="secondary" disabled={mobileSessions.loading} onClick={mobileSessions.more}>
              {mobileSessions.loading ? t('common.loading') : mobileSessions.error ? t('setup.retry')
                : mobileSessions.cursor ? t('dashboard.recentMore') : t('common.refresh')}
            </Button>
          </div>
        )}
      </section>
    </div>
  );
}
