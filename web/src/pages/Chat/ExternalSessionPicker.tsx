import { useEffect, useMemo, useRef, useState } from 'react';
import type { FormEvent, ReactNode } from 'react';
import { ChevronDown, ChevronRight, Folder, FolderOpen, Loader2, Ellipsis, Plus, RefreshCw, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { createExternalProject, createExternalSession, externalPages, type ExternalProject, type ExternalSession, type ExternalSessionBinding } from '@/api/sessions';
import { Badge, Button, Input } from '@/components/ui';
import { cn } from '@/lib/utils';
import { groupExternalSessions, type ProjectGroup } from './externalSessionGroups';

const actionMenuClass = 'flex flex-wrap gap-0.5 rounded-lg border border-gray-200 bg-gray-50 p-1 dark:border-gray-700 dark:bg-gray-900';

export function SessionMenuAction({ children, onClick, disabled }: { children: ReactNode; onClick: () => void; disabled?: boolean }) {
  return (
    <button type="button" onClick={onClick} disabled={disabled}
      className="rounded-md px-3 py-2 text-left text-sm text-gray-800 hover:bg-gray-200 focus-visible:outline focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-accent disabled:opacity-50 dark:text-gray-100 dark:hover:bg-gray-800">
      {children}
    </button>
  );
}

export default function ExternalSessionPicker({ project, selected, onSelect, onCreateSession, onClose }: {
  project: string;
  selected?: string;
  onSelect: (id: string, projectName: string) => Promise<void>;
  onCreateSession: (binding: ExternalSessionBinding, projectName: string) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [sessions, setSessions] = useState<ExternalSession[]>([]);
  const [projects, setProjects] = useState<ExternalProject[]>([]);
  const [cursor, setCursor] = useState<string>();
  const [request, setRequest] = useState<{ cursor?: string }>({});
  const [refreshing, setRefreshing] = useState(false);
  const [partial, setPartial] = useState(false);
  const [loading, setLoading] = useState(true);
  const [selecting, setSelecting] = useState('');
  const [error, setError] = useState('');
  const [query, setQuery] = useState('');
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const [showAll, setShowAll] = useState<Record<string, boolean>>({});
  const [menu, setMenu] = useState('');
  const [addingProject, setAddingProject] = useState(false);
  const [creating, setCreating] = useState(false);
  const creatingRef = useRef(false);

  const copy = async (text: string) => {
    try { await navigator.clipboard.writeText(text); }
    catch { setError(t('chat.sessionActionFailed')); }
    finally { setMenu(''); }
  };
  const menuButton = (key: string) => (
    <button type="button" aria-expanded={menu === key} aria-label={t('chat.nodeActions', { defaultValue: 'Actions' })}
      onClick={() => setMenu(previous => previous === key ? '' : key)} className="shrink-0 rounded-lg p-2 text-gray-500 hover:bg-gray-100 dark:text-gray-400 dark:hover:bg-gray-800">
      <Ellipsis size={16} />
    </button>
  );
  useEffect(() => {
    let active = true;
    setLoading(true);
    setError('');
    let timer: number;
    const load = async (cursor?:string) => {
      if (!active) return;
      let refresh = false;
      try {
        for await (const page of externalPages(project, cursor)) {
          if (!active) return;
          const first = !cursor;
          setSessions(previous => [...new Map([
            ...(first ? [] : previous), ...page.sessions,
          ].map(thread => [thread.id, thread])).values()]);
          if (first) {
            setProjects(page.projects ?? []);
            setRefreshing(!!page.refreshing);
            setPartial(!!page.partial);
            refresh=!!page.refreshing || !!page.partial;
          }
          cursor = page.next_cursor;
          setCursor(cursor);
        }
        if (active) setCursor(undefined);
      } catch (failure) {
        if (active) setError(failure instanceof Error ? failure.message : t('chat.sessionActionFailed'));
        return;
      } finally { if (active) setLoading(false); }
      if (active) timer=window.setTimeout(() => {
        if (!document.hidden && !creatingRef.current) void load();
        else if (active) timer=window.setTimeout(() => void load(),10000);
      },refresh ? 3000 : 10000);
    };
    void load(request.cursor);
    return () => { active = false;clearTimeout(timer); };
  }, [project, request, t]);

  const groups = useMemo(() => groupExternalSessions(projects, sessions, query), [projects, sessions, query]);
  const searching = query.trim() !== '';

  const select = async (id: string, projectName: string) => {
    setSelecting(id);
    setError('');
    try { await onSelect(id, projectName); }
    catch (failure) { setError(failure instanceof Error ? failure.message : t('chat.sessionActionFailed')); }
    finally { setSelecting(''); }
  };

  const create = async (action: () => Promise<void>) => {
    if (creatingRef.current) return;
    creatingRef.current = true;
    setCreating(true);
    setError('');
    try { await action(); }
    catch (failure) { setError(failure instanceof Error ? failure.message : t('chat.sessionActionFailed')); }
    finally {
      creatingRef.current = false;
      setCreating(false);
    }
  };

  const addProject = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const cwd = String(form.get('cwd') ?? '').trim();
    const name = String(form.get('name') ?? '').trim();
    if (!cwd) return;
    void create(async () => {
      const added = await createExternalProject(project, cwd, name);
      setProjects(previous => [...previous.filter(item => item.id !== added.id), added]);
      setQuery('');
      setMenu(added.id);
      setExpanded(previous => ({ ...previous, [added.id]: true }));
      setAddingProject(false);
    });
  };

  const startSession = (group: ProjectGroup) => void create(async () => {
    const binding = await createExternalSession(project, group.projectID ? { project_id: group.projectID } : { cwd: group.path });
    onCreateSession(binding, group.name);
  });
  const close = () => {
    if (!creatingRef.current) onClose();
  };

  return (
    <div className="fixed inset-0 z-50 flex justify-end bg-black/40" onClick={close}>
      <aside role="dialog" aria-modal="true" aria-labelledby="external-session-title"
        className="flex h-full w-full max-w-md flex-col bg-white shadow-xl dark:bg-gray-950" onClick={event => event.stopPropagation()}>
        <header className="border-b border-gray-200 p-4 dark:border-gray-800">
          <div className="flex items-center justify-between gap-2">
            <h2 id="external-session-title" className="text-base font-semibold text-gray-900 dark:text-gray-100">{t('chat.sharedSessions')}</h2>
            <div className="flex gap-1">
              <Button variant="ghost" size="sm" disabled={loading || creating || !!selecting} aria-expanded={addingProject} aria-controls="shared-project-form" onClick={() => setAddingProject(open => !open)}><Plus size={16} />{t('chat.addSharedProject')}</Button>
              <Button variant="ghost" size="sm" aria-label={t('chat.refreshThreads')} disabled={loading || creating || !!selecting} onClick={() => setRequest({})}><RefreshCw size={16} /></Button>
              <Button variant="ghost" size="sm" aria-label={t('chat.closeThreads')} disabled={creating} onClick={close}><X size={18} /></Button>
            </div>
          </div>
          {addingProject && (
            <form id="shared-project-form" className="mt-3 space-y-2 rounded-lg border border-gray-200 p-3 dark:border-gray-700" onSubmit={addProject}>
              <Input name="cwd" label={t('chat.sharedProjectDirectory')} aria-label={t('chat.sharedProjectDirectory')} required autoFocus disabled={creating} />
              <Input name="name" label={t('chat.sharedProjectName')} aria-label={t('chat.sharedProjectName')} maxLength={120} disabled={creating} />
              <div className="flex justify-end gap-2">
                <Button type="button" variant="ghost" size="sm" disabled={creating} onClick={() => setAddingProject(false)}>{t('common.cancel')}</Button>
                <Button type="submit" size="sm" loading={creating}>{t('common.save')}</Button>
              </div>
            </form>
          )}
          <input value={query} onChange={event => setQuery(event.target.value)} placeholder={t('chat.findThreads')}
            aria-label={t('chat.findThreads')} className="mt-3 w-full rounded-lg border border-gray-300 bg-transparent px-3 py-2 text-sm text-gray-900 dark:border-gray-700 dark:text-gray-100" />
        </header>
        <div className="min-h-0 flex-1 overflow-y-auto px-2 py-3">
          {error && <p role="alert" className="mb-3 rounded-lg bg-red-50 p-3 text-sm text-red-700 dark:bg-red-950 dark:text-red-300">{error}</p>}
          {refreshing && <p role="status" className="p-2 text-xs text-gray-500">{t('dashboard.syncHistory')}</p>}
          {partial && <p role="status" className="p-2 text-xs text-amber-600">{t('dashboard.recentPartial')}</p>}
          {!loading && !refreshing && !error && groups.length === 0 && <p className="p-3 text-sm text-gray-500">{t('chat.noMatchingThreads')}</p>}
          {groups.map(group => {
            const selectedItem = group.sessions.find(item => item.id === selected);
            const busy = group.sessions.some(item => item.busy);
            const open = searching || (expanded[group.id] ?? !!selectedItem);
            const limit = Math.max(4, group.sessions.filter(item => item.busy).length);
            const visible = searching || showAll[group.id] ? group.sessions : group.sessions.slice(0, limit);
            const rows = selectedItem && !visible.some(item => item.id === selectedItem.id) ? [...visible, selectedItem] : visible;
            const counts = new Map<string, number>();
            for (const thread of group.sessions) counts.set(thread.name, (counts.get(thread.name) ?? 0) + 1);
            return (
              <section key={group.id} className="mb-0.5">
                <div className="flex items-center" onContextMenu={event => { event.preventDefault(); setMenu(group.id); }}>
                <button type="button" aria-expanded={open} title={group.path}
                  onClick={() => { setMenu(''); setExpanded(previous => ({ ...previous, [group.id]: !open })); }}
                  className="flex min-h-11 min-w-0 flex-1 items-center gap-2 rounded-lg px-2 py-2 text-left text-gray-700 hover:bg-gray-100 dark:text-gray-300 dark:hover:bg-gray-800">
                  {open ? <ChevronDown size={14} className="shrink-0 text-gray-500" /> : <ChevronRight size={14} className="shrink-0 text-gray-500" />}
                  {open ? <FolderOpen size={18} className="shrink-0" /> : <Folder size={18} className="shrink-0" />}
                  <span className="min-w-0 flex-1 truncate text-sm font-medium">{group.name}</span>
                  {busy && <span className="h-2 w-2 shrink-0 rounded-full bg-emerald-500" aria-label={t('chat.turnRunning')} />}
                  <span className="shrink-0 text-xs tabular-nums text-gray-500">{group.sessions.length}</span>
                </button>
                {menuButton(group.id)}
                </div>
                {menu === group.id && (
                  <div className={cn(actionMenuClass, 'ml-7')}>
                    {group.path && <SessionMenuAction disabled={loading || creating || !!selecting} onClick={() => startSession(group)}>{t('chat.createSharedSession')}</SessionMenuAction>}
                    <SessionMenuAction onClick={() => { setExpanded(previous => ({ ...previous, [group.id]: !open })); setMenu(''); }}>
                      {open ? t('chat.collapseProject', { defaultValue: 'Collapse' }) : t('chat.expandProject', { defaultValue: 'Expand' })}
                    </SessionMenuAction>
                    {group.path && <SessionMenuAction onClick={() => void copy(group.path)}>{t('chat.copyDirectory', { defaultValue: 'Copy directory' })}</SessionMenuAction>}
                  </div>
                )}
                {open && (
                  <div className="ml-[25px] border-l border-gray-200 pb-1 pl-2 dark:border-gray-800">
                    {rows.map(item => {
                      const sameName = (counts.get(item.name) ?? 0) > 1;
                      const date = item.updated_at ? new Date(item.updated_at * 1000) : undefined;
                      return (
                        <div key={item.id}>
                        <div className="flex items-center" onContextMenu={event => { event.preventDefault(); setMenu(item.id); }}>
                        <button type="button" aria-current={selected === item.id ? 'true' : undefined}
                          title={item.name + '\n' + item.cwd} disabled={creating || !!selecting} onClick={() => void select(item.id, group.name)}
                          className={cn('flex min-h-10 min-w-0 flex-1 items-center gap-2 rounded-md px-2 py-2 text-left text-sm text-gray-700 dark:text-gray-300',
                            selected === item.id ? 'bg-accent/15 text-gray-950 dark:text-white' : 'hover:bg-gray-100 dark:hover:bg-gray-800')}>
                          <span className="min-w-0 flex-1">
                            <span className="block truncate">{item.name === item.id ? t('chat.createSharedSession') : item.name}</span>
                            {sameName && <span className="mt-0.5 block truncate text-[11px] text-gray-500">{date?.toLocaleString() ?? ''} · {item.id.slice(-8)}</span>}
                          </span>
                          {selecting === item.id && <Loader2 size={14} className="shrink-0 animate-spin" />}
                          {item.busy && <Badge variant="info" className="shrink-0">{t('chat.turnRunning')}</Badge>}
                        </button>
                        {menuButton(item.id)}
                        </div>
                        {menu === item.id && (
                          <div className={actionMenuClass}>
                            <SessionMenuAction disabled={creating || !!selecting} onClick={() => { setMenu(''); void select(item.id, group.name); }}>{t('chat.openThread', { defaultValue: 'Open session' })}</SessionMenuAction>
                            <SessionMenuAction onClick={() => void copy(item.name)}>{t('chat.copyThreadTitle', { defaultValue: 'Copy title' })}</SessionMenuAction>
                            <SessionMenuAction onClick={() => void copy(item.id)}>{t('chat.copyThreadID', { defaultValue: 'Copy session ID' })}</SessionMenuAction>
                          </div>
                        )}
                        </div>
                      );
                    })}
                    {!searching && group.sessions.length > rows.length && (
                      <button type="button" onClick={() => setShowAll(previous => ({ ...previous, [group.id]: true }))}
                        className="px-2 py-2 text-xs text-gray-500 hover:text-accent">{t('chat.moreThreads')} ({group.sessions.length - rows.length})</button>
                    )}
                  </div>
                )}
              </section>
            );
          })}
          {loading && <Loader2 role="status" size={18} className="mx-auto my-4 animate-spin text-gray-500" />}
          {cursor && !loading && <Button variant="secondary" size="sm" disabled={creating} onClick={() => setRequest({ cursor })} className="mx-auto flex"><Plus size={14} />{t('chat.moreThreads')}</Button>}
        </div>
      </aside>
    </div>
  );
}
