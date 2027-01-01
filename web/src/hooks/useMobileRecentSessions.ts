import { useCallback, useEffect, useRef, useState } from 'react';
import { ApiError } from '@/api/client';
import { listRecentSessions, type RecentSession } from '@/api/sessions';

export function useMobileRecentSessions(enabled: boolean) {
  const [sessions, setSessions] = useState<RecentSession[]>([]);
  const [cursor, setCursor] = useState<string>();
  const [expanded, setExpanded] = useState(false);
  const [loading, setLoading] = useState(enabled);
  const [error, setError] = useState('');
  const [refreshing, setRefreshing] = useState(false);
  const visible = useRef(6);
  const [partial, setPartial] = useState(false);
  const pending = useRef(false);
  const footer = useRef<HTMLDivElement>(null);

  const load = useCallback(async (next?: string) => {
    if (!enabled || pending.current) return;
    pending.current = true;
    if (next || visible.current===6) setLoading(true);
    setError('');
    try {
      const page = await listRecentSessions(next,visible.current).catch(error => {
        if (next && error instanceof ApiError && error.status === 410) {
          // A server restart or an expired cursor starts a new listing.
          next = undefined;
          setExpanded(false);
          visible.current=6;
          setCursor(undefined);
          return listRecentSessions();
        }
        throw error;
      });
      visible.current=next ? visible.current+page.sessions.length : Math.max(6,page.sessions.length);
      setSessions(previous => next ? [...previous,...page.sessions] : page.sessions);
      setRefreshing(Boolean(page.refreshing));
      setCursor(page.next_cursor);
      setPartial(Boolean(page.partial));
    } catch (failure) {
      setSessions(old => old.map(row => ({...row,busy:false,live:false,active:false,status_unknown:true})));
      setError(failure instanceof Error ? failure.message : String(failure));
    } finally {
      pending.current = false;
      setLoading(false);
    }
  }, [enabled]);

  useEffect(() => {
    if (!enabled) return;
    void load();
  }, [enabled, load]);

  useEffect(() => {
    if (!enabled) return;
    const refresh = () => { if (!document.hidden) void load(); };
    const timer = setInterval(refresh, refreshing ? 3000 : 5000);
    document.addEventListener('visibilitychange',refresh);
    window.addEventListener('cc:refresh', refresh);
    return () => {
      clearInterval(timer);
      document.removeEventListener('visibilitychange',refresh);
      window.removeEventListener('cc:refresh', refresh);
    };
  }, [enabled, refreshing, load]);

  useEffect(() => {
    if (!enabled || !expanded || !cursor || loading || error || !footer.current ||
      typeof IntersectionObserver === 'undefined') return;
    const observer = new IntersectionObserver(entries => {
      if (entries.some(entry => entry.isIntersecting)) void load(cursor);
    }, { rootMargin: '0px 0px 160px' });
    observer.observe(footer.current);
    return () => observer.disconnect();
  }, [enabled, expanded, cursor, loading, error, load]);

  const more = () => {
    if (loading) return;
    if (cursor) setExpanded(true);
    void load(cursor);
  };
  return { sessions, cursor, loading, error, partial, refreshing, footer, more };
}
