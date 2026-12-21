import type { ReactNode } from 'react';
import { Activity, ArrowLeft, FolderOpen, List, Loader2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import type { ExternalTurnActivity } from '@/api/sessions';

export function MobileChatToolbar({ app, project, directory, title, connection, status, onSwitch }: {
  app?: string;
  project: string;
  directory?: string;
  title: string;
  connection: ReactNode;
  status: ReactNode;
  onSwitch: () => void;
}) {
  const { t } = useTranslation();
  return (
    <header aria-label={t('nav.chat')} className="shrink-0 divide-y divide-gray-200 border-b border-gray-200 text-gray-900 dark:divide-gray-800 dark:border-gray-800 dark:text-white">
      <div className="flex min-h-11 min-w-0 items-center gap-1.5">
        <Link to="/chat" aria-label={t('common.back')} className="grid h-10 w-9 shrink-0 place-items-center rounded-lg text-gray-500 hover:bg-gray-100 dark:hover:bg-gray-800"><ArrowLeft size={18} /></Link>
        <span className="min-w-0 truncate text-sm font-semibold" title={app}>{app || t('nav.projects')}</span>
        <div className="shrink-0 whitespace-nowrap">{connection}</div>
        <button type="button" className="ml-auto flex min-h-10 shrink-0 items-center gap-1 whitespace-nowrap rounded-lg px-2 text-xs font-semibold text-accent hover:bg-accent/10" onClick={onSwitch}>
          <List size={15} aria-hidden="true" />{t('mobileChat.switch')}
        </button>
      </div>
      <div className="flex min-h-9 min-w-0 items-center gap-2 px-2">
        <span title={project} className="max-w-[44%] truncate text-sm font-medium">{project}</span>
        {directory && <span title={directory} className="flex min-w-0 flex-1 items-center gap-1 text-xs text-gray-500 dark:text-gray-400">
          <FolderOpen size={13} className="shrink-0" aria-hidden="true" /><span className="truncate">{directory}</span>
        </span>}
      </div>
      <div className="flex min-h-9 min-w-0 items-center gap-2 px-2">
        <h1 title={title} className="min-w-0 flex-1 truncate text-sm font-medium">{title}</h1>
        {status}
      </div>
    </header>
  );
}

export function MobileActivity({ turns, busy }: { turns: ExternalTurnActivity[]; busy: boolean }) {
  const { t } = useTranslation();
  if (!turns.length && !busy) return null;
  // Do not describe a previously finished turn as the current one if the server
  // has reported a new active turn but not yet returned any items for it.
  const active = turns.find(turn => turn.status === 'inProgress');
  const latest = busy ? active : turns[0];
  const describe = (turn: ExternalTurnActivity) => {
    const done = Math.max(0, turn.commands - turn.running_commands);
    return [
      turn.running_commands > 0 && t('mobileChat.runningCommands', { count: turn.running_commands }),
      done > 0 && t('mobileChat.commands', { count: done }),
      turn.files > 0 && t('mobileChat.files', { count: turn.files }),
      turn.searches > 0 && t('mobileChat.searches', { count: turn.searches }),
      turn.tools > 0 && t('mobileChat.tools', { count: turn.tools }),
    ].filter(Boolean).join(' · ');
  };
  return (
    <details className="mb-2 shrink-0 rounded-xl border border-gray-200 bg-white text-xs text-gray-700 dark:border-gray-800 dark:bg-gray-900 dark:text-gray-200">
      <summary className="flex min-h-10 cursor-pointer items-center gap-2 px-3 py-2">
        {busy ? <Loader2 size={15} className="shrink-0 animate-spin text-accent" /> : <Activity size={15} className="shrink-0" />}
        <span className="shrink-0 font-semibold">{t('mobileChat.activity')}</span>
        <span className="min-w-0 truncate" aria-live="polite">{(latest && (describe(latest) || latest.headline)) || t(busy ? 'chat.turnRunning' : 'mobileChat.noActivity')}</span>
      </summary>
      <ul className="max-h-36 space-y-1 overflow-y-auto border-t border-gray-200 px-3 py-2 dark:border-gray-800">
        {turns.map(turn => <li key={turn.id}>
          {turn.headline && <span className="block font-medium">{turn.headline}</span>}
          {describe(turn) || (!turn.headline && t('chat.turnRunning'))}
        </li>)}
        {!turns.length && <li>{t('mobileChat.noActivity')}</li>}
      </ul>
    </details>
  );
}
