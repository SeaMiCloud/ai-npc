import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import { MessageSquare, Circle, ArrowRight } from 'lucide-react';
import { Card, EmptyState, Badge } from '@/components/ui';
import type { ProjectSummary } from '@/api/projects';
import api from '@/api/client';
import type { RecentSession } from '@/api/sessions';

interface ChatEntry {
  project: ProjectSummary;
  latestSession: RecentSession | null;
}

function timeAgo(iso: string, t: (k: string) => string): string {
  if (!iso) return '';
  const diff = Date.now() - new Date(iso).getTime();
  const mins = Math.floor(diff / 60000);
  if (mins < 1) return t('sessions.justNow');
  if (mins < 60) return `${mins}m`;
  const hours = Math.floor(mins / 60);
  if (hours < 24) return `${hours}h`;
  return `${Math.floor(hours / 24)}d`;
}

export default function ChatList() {
  const { t } = useTranslation();
  const [entries, setEntries] = useState<ChatEntry[]>([]);
  const [loading, setLoading] = useState(true);

  const [error, setError] = useState(false);
  const [partial, setPartial] = useState(false);
  useEffect(() => {
    let active = true, pending = false;
    let timer: number;
    const load = async () => {
      if (pending || !active || document.hidden) return;
      clearTimeout(timer);
      pending = true;
      let delay = 15000;
      try {
        const result = await api.get<{projects: (ProjectSummary & {latest_session?:RecentSession})[]; refreshing?: boolean; partial?: boolean}>('/projects',{preview:'1'});
        if (!active) return;
        const rows = (result.projects ?? []).map(project => ({project,latestSession:project.latest_session ?? null}));
        rows.sort((a,b) => Number(!!b.latestSession?.busy)-Number(!!a.latestSession?.busy) ||
          (Date.parse(b.latestSession?.updated_at ?? '')||0)-(Date.parse(a.latestSession?.updated_at ?? '')||0));
        setEntries(rows);
        setError(false);
        setPartial(!!result.partial);
        if (result.refreshing || result.partial) delay=4000;
      } catch {
        if (active) setError(true);
      } finally {
        pending = false;
        if (active) {setLoading(false);timer=window.setTimeout(load,delay);}
      }
    };
    void load();
    window.addEventListener('cc:refresh', load);
    window.addEventListener('focus', load);
    document.addEventListener('visibilitychange', load);
    return () => {
      active=false;
      clearTimeout(timer);
      window.removeEventListener('cc:refresh',load);
      window.removeEventListener('focus',load);
      document.removeEventListener('visibilitychange',load);
    };
  }, []);

  if (loading && entries.length === 0) {
    return <div className="flex items-center justify-center h-64 text-gray-400 animate-pulse">Loading...</div>;
  }

  return (
    <div className="animate-fade-in space-y-4 ">
      <h2 className="text-lg font-bold text-gray-900 dark:text-white">{t('nav.chat')}</h2>

      {(partial || error) && <p role="status" className="text-xs text-amber-600">{t('dashboard.recentPartial')}</p>}
      {entries.length === 0 ? (
        <EmptyState message={t('chat.noChats')} icon={MessageSquare} />
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4">
          {entries.map(({ project, latestSession }) => {
            const hasLive = latestSession?.busy || latestSession?.live;
            const lastMsg = latestSession?.last_message;
            const ts = latestSession?.updated_at || '';

            return (
              <Link key={project.name} to={`/chat/${project.name}`}>
                <Card hover className="h-full flex flex-col">
                  <div className="flex items-start justify-between mb-3">
                    <div className="flex items-center gap-2">
                      <MessageSquare size={18} className="text-accent" />
                      <h3 className="font-semibold text-gray-900 dark:text-white">{project.name}</h3>
                      {hasLive && <Circle size={6} className="fill-emerald-500 text-emerald-500" />}
                    </div>
                    <ArrowRight size={16} className="text-gray-300 dark:text-gray-600" />
                  </div>

                  <div className="flex-1 min-h-[2rem] mb-3">
                    {latestSession?.desktop_project ? (
                      <p className="text-xs text-gray-600 dark:text-gray-300 truncate">{latestSession.name}<span className="block truncate text-gray-500">{latestSession.desktop_project}</span></p>
                    ) : latestSession?.name ? (
                      <p className="text-xs text-gray-500 dark:text-gray-400 line-clamp-2">{latestSession.name}</p>
                    ) : lastMsg ? (
                      <p className="text-xs text-gray-500 dark:text-gray-400 line-clamp-2 leading-relaxed">
                        {lastMsg.content.replace(/\n/g, ' ').slice(0, 120)}
                      </p>
                    ) : (
                      <p className="text-xs text-gray-400 dark:text-gray-500 italic">
                        {t('chat.noMessages')}
                      </p>
                    )}
                  </div>

                  <div className="flex items-center justify-between text-xs text-gray-500 dark:text-gray-400 mt-auto pt-3 border-t border-gray-100 dark:border-gray-800">
                    <div className="flex items-center gap-1.5">
                      <Badge className="text-[9px]">{project.agent_type}</Badge>
                      {project.platforms?.slice(0, 2).map((pl) => <Badge key={pl}>{pl}</Badge>)}
                      {(project.platforms?.length ?? 0) > 2 && (
                        <Badge>+{project.platforms!.length - 2}</Badge>
                      )}
                    </div>
                    <div className="flex items-center gap-2">
                      <span>{project.sessions_count} {t('chat.sessions', 'sessions')}</span>
                      {ts && <span className="text-gray-400">{timeAgo(ts, t)}</span>}
                    </div>
                  </div>
                </Card>
              </Link>
            );
          })}
        </div>
      )}
    </div>
  );
}
