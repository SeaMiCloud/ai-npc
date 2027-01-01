import { accountCenter, ssoMarker } from '@/sso';
import {useEffect, useState} from 'react';
import {getNpc} from '@/api/npc';
import { LogOut, ArrowLeftRight, Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { useAuthStore } from '@/store/auth';
import { bridgeApp, forgetProfile, lastMode, remembersToken, savedAccount, savedServer, type LoginMode } from '@/profiles';
import { isLocalSession } from '@/api/client';

export default function MobileSettings({ server = window.location.origin }: { server?: string }) {
  const { t } = useTranslation();
  const {token, serverUrl, logout} = useAuthStore();
  const sso = token===ssoMarker;
  const [account, setAccount] = useState<boolean>();
  const [stored,setStored]=useState(true);
  const [error,setError]=useState('');
  const navigate = useNavigate();
  useEffect(() => {
    let active = true;
    getNpc().then(data => { if (active) setAccount(data.account); }).catch(() => {});
    return () => { active = false; };
  }, []);
  const center=accountCenter();
  const gateway = center ? new URL(center,location.origin).origin : '';
  const [selected]=useState(lastMode);
  const local=isLocalSession(token);
  const method: LoginMode | undefined = serverUrl ? 'token' :
    !local && (sso || token.startsWith('npc-session-')) && selected!=='token' ? selected || undefined : undefined;
  const accountId=method && method!=='token' && stored ? savedAccount(method) : '';
  const methodName=method==='token' ? t('login.byToken') : method==='phone' ? t('npc.phoneLogin')
    : method==='email' ? t('npc.emailLogin') : local ? t('login.localAccess') : sso ? 'SSO' : account ? t('npc.registration') : t('login.byToken');
  const canForget=method && stored && (accountId || (method==='token' && savedServer()===serverUrl));
  async function forget() {
    if (!method) return;
    try {await forgetProfile(method);setStored(false);}
    catch {setError(t('login.noVault'));}
  }
  const row=(label:string,value:string)=>(
    <div className="space-y-1 p-4">
      <dt className="text-sm font-medium">{label}</dt>
      <dd className="break-all text-sm text-gray-600 dark:text-gray-300">{value}</dd>
    </div>
  );
  return (
    <section className="mx-auto w-full max-w-md p-2 pt-4 text-gray-900 dark:text-white">
      <h1 className="mb-4 text-xl font-semibold">{t('projects.settings')}</h1>
      <dl className="divide-y divide-gray-200 rounded-2xl border border-gray-200 bg-white dark:divide-white/10 dark:border-white/10 dark:bg-white/5">
        {row(t('login.method'),methodName)}
        {row(t('login.serverUrl'),serverUrl || gateway || server)}
        {accountId && row(t(method==='phone'?'npc.phone':'npc.email'),accountId)}
        {method==='token' && row('Token',stored&&remembersToken()?t('login.protected'):t('login.thisSession'))}
        {row(t('npc.mode'),t(account===undefined?'npc.unknown':account?'npc.registration':'npc.bridge'))}
      </dl>
      {center && <a className="mt-4 block py-2 text-sm text-accent" href={center}>{t('npc.manageGateway')}</a>}
      {(bridgeApp || center || serverUrl) && (
        <a className="mt-4 flex min-h-11 items-center justify-center gap-2 rounded-xl border border-gray-300 text-sm dark:border-gray-700"
          href={bridgeApp ? '/bridge-ui/login' : center ? gateway+'/?login='+(method==='email'?'email':'phone') : '/login'}>
          <ArrowLeftRight size={16}/>{t('login.switch')}
        </a>
      )}
      {canForget && <button type="button" onClick={()=>void forget()} className="mt-2 flex min-h-11 w-full items-center justify-center gap-2 text-sm text-gray-500 dark:text-gray-400">
        <Trash2 size={15}/>{t('login.forget')}
      </button>}
      {error && <p role="alert" className="text-sm text-red-500">{error}</p>}
      <button type="button" className="mt-5 flex min-h-12 w-full items-center justify-center gap-2 rounded-xl border border-red-200 bg-white text-sm font-semibold text-red-700 focus-visible:outline focus-visible:outline-2 dark:border-red-900 dark:bg-gray-950/30 dark:text-red-300"
        onClick={() => {
          logout();
          if (!sso) navigate('/login', { replace: true });
        }}>
        <LogOut size={17} aria-hidden="true" />
        {t('login.logout')}
      </button>
    </section>
  );
}
