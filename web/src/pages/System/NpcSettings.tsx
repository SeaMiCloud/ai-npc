import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Network, Play, Square, Save, RefreshCw } from 'lucide-react';
import { Card, Button, Input, Badge } from '@/components/ui';
import { getNpc, saveNpc, startNpc, stopNpc, type NpcStatus, type NpcSettings } from '@/api/npc';

export default function NpcSettingsCard() {
  const { t } = useTranslation();
  const [status, setStatus] = useState<NpcStatus>();
  const [draft, setDraft] = useState<NpcSettings>({ enabled: false, server_addr: '', transport: 'tcp' });
  const [key, setKey] = useState('');
  const [working, setWorking] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  useEffect(() => {
    let active = true;
    getNpc().then(data => {
      if (!active) return;
      setStatus(data);
      setDraft({ enabled: data.enabled, server_addr: data.server_addr ?? '', transport: data.transport ?? 'tcp' });
    }).catch(failure => active && setError(String(failure.message ?? failure)));
    return () => { active = false; };
  }, []);

  useEffect(() => {
    if (working || !status) return;
    let active = true;
    const timer = setInterval(() => {
      getNpc().then(data => { if (active) setStatus(data); }).catch(() => {});
    }, 5000);
    return () => { active = false; clearInterval(timer); };
  }, [working, Boolean(status)]);

  const updateStatus = async (action: () => Promise<NpcStatus>, saved = false) => {
    setWorking(true);
    setError('');
    setNotice('');
    try {
      const result = await action();
      setStatus(result);
      if (saved) {
        setKey('');
        setDraft({ enabled: result.enabled, server_addr: result.server_addr ?? '', transport: result.transport ?? 'tcp' });
      }
      setNotice(t('npc.updated'));
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : String(failure));
      try { setStatus(await getNpc()); } catch { /* keep the prior status */ }
    } finally {
      setWorking(false);
    }
  };

  const dirty = !status || draft.enabled !== status.enabled ||
    draft.server_addr.trim() !== (status.server_addr ?? '') ||
    draft.transport !== (status.transport ?? 'tcp') || key !== '';

  const connectionState = status?.state ?? (status?.running ? 'running' : status ? 'stopped' : 'unknown');

  return (
    <Card>
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex gap-2.5 min-w-0">
          <Network size={19} className="mt-0.5 shrink-0 text-accent" />
          <div>
            <h2 className="text-sm font-semibold text-gray-900 dark:text-white">{t('npc.title')}</h2>
            <p className="mt-1 text-xs text-gray-500">{t('npc.description')}</p>
          </div>
        </div>
        <Badge variant={connectionState === 'connected' ? 'success' : 'default'}>{t(`npc.${connectionState}`)}</Badge>
      </div>
      <div className="mt-4 grid gap-4 md:grid-cols-2">
        <div>
          <label htmlFor="npc-server" className="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">{t('npc.server')}</label>
          <Input id="npc-server" value={draft.server_addr} placeholder="nps.example.com:8024" onChange={event => setDraft(old => ({ ...old, server_addr: event.target.value }))} disabled={working || !status} />
        </div>
        <div>
          <label htmlFor="npc-key" className="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">{t('npc.key')}</label>
          <Input id="npc-key" type="password" autoComplete="new-password" placeholder={status?.vkey_set ? t('npc.keySaved') : t('npc.keyPlaceholder')} value={key} onChange={event => setKey(event.target.value)} disabled={working || !status} />
        </div>
        <div>
          <label htmlFor="npc-transport" className="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">{t('npc.transport')}</label>
          <select id="npc-transport" value={draft.transport} onChange={event => setDraft(old => ({ ...old, transport: event.target.value as NpcSettings['transport'] }))} disabled={working || !status}
            className="w-full rounded-lg border border-gray-300 bg-transparent px-3 py-2 text-sm dark:border-gray-700 dark:bg-gray-900 dark:text-white">
            <option value="tcp">TCP</option>
            <option value="kcp">KCP</option>
          </select>
        </div>
        <label className="flex items-center gap-2 self-end py-3 text-sm text-gray-700 dark:text-gray-300">
          <input type="checkbox" className="accent-accent" checked={draft.enabled} disabled={working || !status} onChange={event => setDraft(old => ({ ...old, enabled: event.target.checked }))} />
          {t('npc.autoStart')}
        </label>
      </div>
      <p className="mt-3 text-xs text-gray-500">
        {t('npc.mapping', { port: status?.local_service_port || 59900 })}
      </p>
      {status?.last_error && <p className="mt-2 break-words text-xs text-amber-600 dark:text-amber-300">{status.last_error}</p>}
      {error && <p role="alert" className="mt-3 break-words text-sm text-red-600 dark:text-red-400">{error}</p>}
      {notice && <p role="status" className="mt-3 text-sm text-accent">{notice}</p>}
      <div className="mt-4 flex flex-wrap gap-2">
        <Button type="button" loading={working} disabled={!status || !dirty} onClick={() => void updateStatus(
          () => saveNpc({ ...draft, server_addr: draft.server_addr.trim(), ...(key ? { vkey: key } : {}) }), true)}>
          <Save size={15} />{t('npc.save')}
        </Button>
        <Button type="button" variant="secondary" disabled={working || dirty || !status?.configured || status.running} onClick={() => void updateStatus(startNpc, true)}>
          <Play size={15} />{t('npc.start')}
        </Button>
        <Button type="button" variant="danger" disabled={working || !status?.running} onClick={() => void updateStatus(stopNpc, true)}>
          <Square size={15} />{t('npc.stop')}
        </Button>
        <Button type="button" variant="ghost" disabled={working} onClick={() => void updateStatus(getNpc)}>
          <RefreshCw size={15} />{t('npc.refresh')}
        </Button>
      </div>
    </Card>
  );
}
