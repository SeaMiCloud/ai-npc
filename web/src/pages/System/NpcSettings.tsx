import {AccountInput, useAccountInput} from '@/components/AccountInput';
import {ApiError, isLocalSession} from '@/api/client';
import {loginAndBind,requestBindingCode} from '@/api/npc';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useAuthStore } from '@/store/auth';
import { Network, Play, Square, Save, RefreshCw } from 'lucide-react';
import { Card, Button, Input, Badge } from '@/components/ui';
import { getNpc, saveNpc, startNpc, stopNpc, type NpcStatus, type NpcSettings } from '@/api/npc';

export default function NpcSettingsCard() {
  const { t } = useTranslation();
  const [status, setStatus] = useState<NpcStatus>();
  const [draft, setDraft] = useState<NpcSettings>({ account: true, enabled: false, server_addr: '', transport: 'tcp' });
  const [key, setKey] = useState('');
  const input = useAccountInput();
  const {account:identity, code} = input;
  const [host, setHost] = useState('');
  const [working, setWorking] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  useEffect(() => {
    let active = true;
    getNpc().then(data => {
      if (!active) return;
      setStatus(data);
      setHost(data.account_host);
      setDraft({ account: data.account, enabled: data.enabled, server_addr: data.server_addr ?? '', transport: data.transport ?? 'tcp' });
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
        if (!isLocalSession(useAuthStore.getState().token) &&
            !!(status?.account && status.paired) !== (result.account && result.paired)) {
          useAuthStore.getState().logout();
          return;
        }
        input.reset();
        setHost(result.account_host);

        setDraft({ account: result.account, enabled: result.enabled, server_addr: result.server_addr ?? '', transport: result.transport ?? 'tcp' });
      }
      setNotice(t('npc.updated'));
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : String(failure));
      try { setStatus(await getNpc()); } catch { /* keep the prior status */ }
    } finally {
      setWorking(false);
    }
  };

  const domain = host.trim().toLowerCase().replace(/^https:\/\//, '').replace(/\/(register\/?)?$/, '');
  const validHost = /^[a-z0-9]+(?:[.-][a-z0-9-]+)*$/.test(domain);
  const needsLogin = draft.account && (!status?.paired || domain !== status.account_host || !!identity || !!code);
  const clearMessage = () => {setNotice('');setError('');};
  const bind = async (login:boolean) => {
    if (working || !status || !validHost || !input.valid || (login && (!input.pending || code.length!==6))) return;
    clearMessage();
    setWorking(true);
    try {
      const result = login
        ? await loginAndBind(domain,identity.trim(),code,!!input.confirm,draft.enabled)
        : await requestBindingCode(domain,identity.trim(),!!input.confirm);
      if ('status' in result) {
        if ('session' in result) useAuthStore.getState().login(result.session);
        const saved = result.status;
        setStatus(saved);
        setHost(saved.account_host);
        setDraft({account:true,enabled:saved.enabled,server_addr:saved.server_addr,transport:saved.transport});
        input.reset();
        setNotice(t('npc.bound'));
      } else {
        input.sent(result.confirm);
      }
    } catch (failure) {
      const http = failure instanceof ApiError ? failure.status : 0;
      if (http===410) input.reset(identity);
      setError(t(http===429 ? 'npc.retry' : http===410 ? 'npc.expiredCode'
        : login && http===403 ? 'npc.verifyFailed' : 'npc.bindingFailed'));
    } finally {
      setWorking(false);
    }
  };
  const dirty = !status || draft.enabled !== status.enabled || draft.account !== status.account ||
    (draft.account ? domain !== status.account_host || !!identity || !!code
      : draft.server_addr.trim() !== status.server_addr || draft.transport !== status.transport || !!key);

  const connectionState = status?.state ?? (status?.running ? 'running' : status ? 'stopped' : 'unknown');

  return (
    <Card className="text-gray-800 dark:text-gray-200">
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
      <fieldset disabled={working || !status} className="mt-5">
        <legend className="mb-2 text-sm font-medium">{t('npc.mode')}</legend>
        <div className="grid grid-cols-2 gap-2 rounded-xl bg-gray-100 p-1 dark:bg-white/5">
          {[true,false].map(account => (
            <label key={String(account)} className={'flex items-center justify-center gap-2 rounded-lg px-2 py-2.5 text-sm cursor-pointer ' +
              (draft.account === account ? 'bg-white font-semibold shadow-sm dark:bg-gray-800 dark:text-white' : 'text-gray-600 dark:text-gray-400')}>
              <input type="radio" name="npcMode" checked={draft.account === account} className="accent-accent" onChange={()=>{
                input.reset(); setKey(''); setHost(status?.account_host ?? ''); setError(''); setNotice('');
                setDraft({account,enabled:draft.enabled,server_addr:status?.server_addr ?? '',transport:status?.transport ?? 'tcp'});
              }} />
              {t(account ? 'npc.registration' : 'npc.bridge')}
            </label>
          ))}
        </div>
      </fieldset>
      <div className="mt-4 grid gap-4 md:grid-cols-2">
        {draft.account ? <>
          <label className="md:col-span-2 text-sm">{t('npc.host')}<Input value={host} onChange={e => {
            setHost(e.target.value); input.reset(identity); clearMessage();
          }} disabled={working || !status} /></label>
          <div className="md:col-span-2 space-y-3">
            <AccountInput input={input} disabled={working || !status} sendDisabled={!validHost}
              onSend={()=>void bind(false)} onEdit={clearMessage} />
            <p className="text-xs text-gray-500">{t('npc.bindHelp')} {validHost && <a className="text-emerald-700 dark:text-emerald-400 underline break-all" href={'https://' + domain + '/register'} target="_blank" rel="noopener noreferrer">{t('npc.registerNow')} ↗</a>}</p>
          </div>
        </> : <>
        <div>
          <label htmlFor="npc-server" className="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">{t('npc.server')}</label>
          <Input id="npc-server" value={draft.server_addr} placeholder="nps.example.com:8024" onChange={event => setDraft(old => ({ ...old, server_addr: event.target.value }))} disabled={working || !status} />
        </div>
        <div>
          <label htmlFor="npc-key" className="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">Token (VKey)</label>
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
        </>}
        <label className="flex items-center gap-2 self-end py-3 text-sm text-gray-700 dark:text-gray-300">
          <input type="checkbox" className="accent-accent" checked={draft.enabled} disabled={working || !status} onChange={event => setDraft(old => ({ ...old, enabled: event.target.checked }))} />
          {t('npc.autoStart')}
        </label>
      </div>
      <p className="mt-3 text-xs text-gray-500">
        {!draft.account && t('npc.mapping', { port: status?.local_service_port || 59900 })}
      </p>
      {status?.account===draft.account && status?.last_error && <p className="mt-2 break-words text-xs text-amber-600 dark:text-amber-300">{status.last_error}</p>}
      {error && <p role="alert" className="mt-3 break-words text-sm text-red-600 dark:text-red-400">{error}</p>}
      {notice && <p role="status" className="mt-3 text-sm text-accent">{notice}</p>}
      <div className="mt-4 flex flex-wrap gap-2">
        {draft.account && <Button type="button" loading={working}
          disabled={!status || !validHost || !input.valid || !input.pending || code.length!==6} onClick={()=>void bind(true)}>
          {t('npc.loginBind')}
        </Button>}
        {!needsLogin && <Button type="button" loading={working} disabled={!status || !dirty || (draft.account ? !validHost : draft.enabled && (!draft.server_addr.trim() || (!key && !status.vkey_set)))} onClick={() => void updateStatus(
          () => saveNpc({ ...draft, server_addr: draft.server_addr.trim(), ...(draft.account ? { account_host:domain } : key ? { vkey: key } : {}) }), true)}>
          <Save size={15} />{t('npc.save')}
        </Button>}
        <Button type="button" variant="secondary" disabled={working || dirty || !status?.configured || status.running} onClick={() => void updateStatus(startNpc, true)}>
          <Play size={15} />{t('npc.start')}
        </Button>
        <Button type="button" variant="danger" disabled={working || dirty || !status?.running} onClick={() => void updateStatus(stopNpc, true)}>
          <Square size={15} />{t('npc.stop')}
        </Button>
        <Button type="button" variant="ghost" disabled={working} onClick={() => void updateStatus(getNpc)}>
          <RefreshCw size={15} />{t('npc.refresh')}
        </Button>
      </div>
    </Card>
  );
}
