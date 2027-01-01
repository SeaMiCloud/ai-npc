import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { Eye, EyeOff } from 'lucide-react';
import { useAuthStore } from '@/store/auth';
import { bridgeApp, readBridgeToken, remembersToken, saveBridge, savedServer, serviceOrigin, validateBridge, forgetToken } from '@/profiles';

export default function BridgeLogin() {
  const {t} = useTranslation();
  const navigate = useNavigate();
  const [address,setAddress]=useState(()=>savedServer() || (bridgeApp ? '' : location.origin));
  const [token,setToken]=useState('');
  const [saved,setSaved]=useState(()=>remembersToken() && !!savedServer());
  const [remember,setRemember]=useState(remembersToken);
  const [visible,setVisible]=useState(false);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState('');
  const field='mt-1 block w-full min-w-0 rounded-xl border border-gray-300 bg-transparent px-3 py-3 text-base dark:border-gray-600';
  useEffect(()=>{
    const failure=sessionStorage.getItem('npc.bridge.failure');
    if (failure) {
      sessionStorage.removeItem('npc.bridge.failure');
      setError(t(failure==='invalid'?'login.invalidToken':'login.unreachable'));
    }
  },[t]);
  async function submit(e:React.FormEvent) {
    e.preventDefault();
    if (busy) return;
    setBusy(true);
    setError('');
    try {
      const origin=serviceOrigin(address);
      const secret=token.trim() || (saved && await readBridgeToken(origin).catch(()=>'')) || '';
      if (!secret) throw Error('invalid');
      await validateBridge(origin,secret);
      try {await saveBridge(origin,secret,remember);}
      catch {
        if (remember) {setError(t('login.noVault'));return;}
      }
      useAuthStore.getState().login(secret,origin);
      setToken('');
      navigate('/', {replace:true});
    } catch (err) {
      const reason=err instanceof Error ? err.message : '';
      if (reason==='invalid' && !token && saved) {setSaved(false);await forgetToken().catch(()=>{});}
      setError(t(reason==='address'?'login.invalidServer':reason==='invalid'?'login.invalidToken':'login.unreachable'));
    } finally {setBusy(false);}
  }
  return <main className="flex min-h-screen items-center justify-center bg-gray-50 p-4 dark:bg-gray-950">
    <form onSubmit={submit} className="w-full max-w-sm space-y-4 rounded-2xl border border-gray-200 bg-white p-5 text-sm text-gray-900 dark:border-white/10 dark:bg-white/5 dark:text-white">
      <h1 className="flex items-center gap-2 text-xl font-semibold"><img src="/favicon.svg" width={32} height={32} alt=""/>AI-NPC</h1>
      <p className="text-gray-600 dark:text-gray-300">{t('login.bridgeHint')}</p>
      {bridgeApp && <div className="flex gap-1 rounded-xl bg-gray-100 p-1 dark:bg-gray-800">
        <a className="flex-1 py-2 text-center" href="/?login=phone">{t('npc.phoneLogin')}</a>
        <a className="flex-1 py-2 text-center" href="/?login=email">{t('npc.emailLogin')}</a>
        <span className="flex-1 rounded-lg bg-white py-2 text-center font-semibold shadow-sm dark:bg-gray-700">{t('login.byToken')}</span>
      </div>}
      <label className="block">{t('login.serverUrl')}
        <input id="bridge-server" className={field} inputMode="url" autoCapitalize="none" autoComplete="off" spellCheck={false}
         placeholder="https://npc.example.com:59900" required maxLength={300} disabled={busy} value={address}
         onChange={e=>{setAddress(e.target.value);setToken('');setSaved(false);setVisible(false);setError('');}}/>
      </label>
      <div>
        <label htmlFor="mobile-token">Token</label>
        <div className="relative">
          <input id="mobile-token" type={visible?'text':'password'} autoComplete="off" autoCapitalize="none" spellCheck={false}
            className={field+' pr-12'} disabled={busy} value={token} maxLength={4096} required={!saved}
            onChange={e=>{setToken(e.target.value);setError('');}} placeholder={saved?t('login.savedToken'):t('login.token')}/>
          <button type="button" aria-label={t(visible?'access.hide':'access.show')} className="absolute right-0 top-0 grid h-full w-12 place-items-center" onClick={()=>setVisible(!visible)}>
           {visible?<EyeOff size={18}/>:<Eye size={18}/>}
          </button>
        </div>
      </div>
      <label className="flex items-center gap-2"><input type="checkbox" className="size-4 accent-accent" checked={remember} disabled={busy} onChange={e=>setRemember(e.target.checked)}/>{t('login.rememberToken')}</label>
      {error && <p role="alert" className="text-sm text-red-600 dark:text-red-300">{error}</p>}
      <button type="submit" disabled={busy || !address.trim() || (!saved&&!token.trim())} className="w-full rounded-xl bg-accent py-3 text-base font-semibold text-black disabled:opacity-50">{t(busy?'common.loading':'npc.login')}</button>
    </form>
  </main>;
}
