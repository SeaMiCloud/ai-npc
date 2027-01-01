import BridgeLogin from './BridgeLogin';
import {bridgeApp, rememberAccount, savedAccount, lastMode, serviceOrigin, validateBridge, saveBridge} from '@/profiles';
import {AccountInput, useAccountInput} from '@/components/AccountInput';
import { useState, useEffect } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Zap, AlertCircle, Languages, Sun, Moon, Monitor, ExternalLink } from 'lucide-react';
import { useAuthStore } from '@/store/auth';
import { useThemeStore } from '@/store/theme';
import { api } from '@/api/client';
import { getStatus } from '@/api/status';
import { gatewayBase } from '@/gateway';

const languages = [
  { code: 'en', label: 'EN' },
  { code: 'zh', label: '中' },
  { code: 'zh-TW', label: '繁' },
  { code: 'ja', label: '日' },
  { code: 'ko', label: '한' },
  { code: 'es', label: 'ES' },
  { code: 'ru', label: 'RU' },
];

type ConsoleMode = { mode: 'setup' | 'account' | 'bridge'; account_host?: string };

function RegistrationPrompt({ host }: { host?: string }) {
  const { t } = useTranslation();
  // Older devices only report their mode. Only a gateway page has a same-origin /register.
  const domain = host || (gatewayBase && location.protocol === 'https:' ? location.hostname : '');
  if (!/^[a-z0-9.-]+$/i.test(domain)) return null;
  return (
    <p className="text-center text-sm text-gray-600 dark:text-gray-300">
      {t('npc.noAccount')}{' '}
      <a href={'https://' + domain + '/register'} target="_blank" rel="noopener noreferrer"
        className="inline-flex items-center gap-1 py-2 font-semibold text-emerald-700 dark:text-emerald-400 underline underline-offset-4">
        {t('npc.registerNow')} <ExternalLink size={14} aria-hidden="true" />
      </a>
    </p>
  );
}

export default function Login({ mobile = false }: { mobile?: boolean }) {
  if (bridgeApp) return <BridgeLogin />;
  return <ConsoleLogin mobile={mobile}/>;
}

function ConsoleLogin({mobile}:{mobile:boolean}) {
  const { t, i18n } = useTranslation();
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const loginStore = useAuthStore((s) => s.login);
  const { theme, setTheme } = useThemeStore();
  const [token, setToken] = useState('');
  const [serverUrl, setServerUrl] = useState('');
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  const [mode, setMode] = useState<ConsoleMode['mode'] | 'failed'>();
  const [accountHost, setAccountHost] = useState<string>();
  const input = useAccountInput();
  const {account,code} = input;
  const [sending, setSending] = useState(false);
  const [initialToken] = useState(() => mobile ? '' : searchParams.get('token') || '');
  const [alreadySignedIn] = useState(() => useAuthStore.getState().isAuthenticated);

  useEffect(() => {
    if (alreadySignedIn) { navigate('/', {replace:true}); return; }
    let active = true;
    if (searchParams.has('token')) navigate('/login', {replace:true});
    api.get<ConsoleMode>('/auth/mode').then(async data => {
      if (!active) return;
      setAccountHost(data.account_host);
      setMode(data.mode);
      if (data.mode==='account') {
        const type=lastMode()==='email'?'email':'phone';
        input.setType(type);
        input.reset(savedAccount(type));
      }
      if (data.mode==='account' || !initialToken) return;
      setLoading(true);
      try {
        api.setToken(initialToken);
        await getStatus();
        if (!active) return;
        loginStore(initialToken);
        navigate(data.mode==='setup' ? '/system' : '/', { replace: true });
      } catch {
        if (!active) return;
        setError(t('login.invalidToken'));
        api.setToken('');
      } finally {
        if (active) setLoading(false);
      }
    }).catch(()=>{ if (active) setMode('failed'); });
    return ()=>{ active=false; };
  }, [alreadySignedIn, initialToken, searchParams, loginStore, navigate, t]);

  async function sendCode() {
    setSending(true);
    setError('');
    try {
      await api.post('/auth/code',{account:account.trim()});
      input.sent();
    } catch { setError(t('npc.sendFailed')); }
    finally { setSending(false); }
  }

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (mode==='account') {
      if (loading || !input.valid || code.length!==6) return;
      setLoading(true);
      setError('');
      try {
        const {session}=await api.post<{session:string}>('/auth/login',{account:account.trim(),code});
        try {rememberAccount(input.type,account);} catch { /* storage is optional */ }
        loginStore(session);
        navigate('/', {replace:true});
      } catch { setError(t('npc.verifyFailed')); }
      finally {setLoading(false);}
      return;
    }
    if (!token.trim() || !mode || mode==='failed') return;
    setLoading(true);
    setError('');
    try {
      if (serverUrl.trim()) {
        const origin=serviceOrigin(serverUrl);
        await validateBridge(origin,token.trim());
        await saveBridge(origin,token.trim(),false);
        loginStore(token.trim(),origin);
      } else {
        api.setToken(token.trim());
        await getStatus();
        loginStore(token.trim());
      }
      navigate(mode==='setup' && !mobile ? '/system' : '/', { replace: mobile });
    } catch {
      setError(t('login.invalidToken'));
      api.setToken('');
    } finally {
      setLoading(false);
    }
  };

  if (!mode || mode==='failed' || mode==='account') {
    return <main className="min-h-screen flex items-center justify-center bg-gray-50 dark:bg-gray-950 p-5">
      <div className="w-full max-w-sm rounded-2xl border border-gray-200 dark:border-white/10 bg-white dark:bg-white/5 p-6 text-gray-900 dark:text-white shadow-sm">
        <h1 className="flex items-center gap-2 font-semibold text-xl"><img src="/favicon.svg" width={28} height={28} alt="" />AI-NPC</h1>
        {mode==='failed' && <button className="mt-5" onClick={()=>location.reload()}>{t('npc.refresh')} ↻</button>}
        {mode==='account' && <form className="mt-5 space-y-4 text-sm" onSubmit={handleSubmit}>
          <p className="text-gray-600 dark:text-gray-300">{t('npc.boundLogin')}</p>
          <AccountInput input={input} disabled={sending || loading} onSend={sendCode} onEdit={()=>setError('')} onTypeChange={type=>input.reset(savedAccount(type))} />
          {error && <p role="alert" className="text-red-500">{error}</p>}
          <button type="submit" className="w-full py-3 rounded-xl bg-accent text-black font-semibold disabled:opacity-50" disabled={sending || loading || !input.valid || code.length!==6}>{t('npc.login')}</button>
          <RegistrationPrompt host={accountHost} />
          {gatewayBase && <a className="block text-center text-sm text-gray-500 underline" href="/?manage=1">{t('npc.manageGateway')}</a>}
        </form>}
      </div>
    </main>;
  }

  if (mobile && mode==='bridge') return <BridgeLogin />;
  if (mobile) {
    return (
      <div className="flex min-h-screen flex-col bg-gray-50 dark:bg-gray-950">
        <main className="flex flex-1 items-start justify-center p-5 pt-12">
          <form onSubmit={handleSubmit} className="w-full max-w-sm space-y-4 rounded-2xl border border-gray-200 bg-white p-5 text-gray-900 dark:border-white/10 dark:bg-white/5 dark:text-white">
            <h1 className="flex items-center gap-2 text-lg font-semibold"><img src="/favicon.svg" width={28} height={28} alt="" />AI-NPC</h1>
            {mode==='setup' && <p className="text-sm">{t('npc.setup')}</p>}
            <label htmlFor="mobile-token" className="block text-base font-semibold">{t('login.token')}</label>
            <input
              id="mobile-token"
              type="password"
              value={token}
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              onChange={(e) => setToken(e.target.value)}
              className="min-h-12 w-full rounded-xl border border-gray-300 bg-transparent px-3 text-base focus:outline focus:outline-2 focus:outline-accent dark:border-gray-600"
            />
            {error && <p role="alert" className="text-sm text-red-700 dark:text-red-300">{error}</p>}
            <button
              type="submit"
              disabled={loading || !token.trim()}
              className="min-h-12 w-full rounded-xl bg-accent text-sm font-semibold text-black disabled:opacity-50"
            >
              {t('login.connect')}
            </button>
            {mode==='setup' && <RegistrationPrompt host={accountHost} />}
          </form>
        </main>
      </div>
    );
  }

  const themeIcons = { light: Sun, dark: Moon, system: Monitor };
  const nextTheme: Record<string, 'light' | 'dark' | 'system'> = { light: 'dark', dark: 'system', system: 'light' };
  const ThemeIcon = themeIcons[theme];

  return (
    <div className="min-h-screen flex items-center justify-center bg-gradient-to-b from-gray-100 to-white dark:from-gray-950 dark:to-gray-900 p-4">
      {/* Top right controls */}
      <div className="fixed top-4 right-4 flex items-center gap-2">
        <div className="flex bg-white/80 dark:bg-gray-800/80 backdrop-blur rounded-lg border border-gray-200 dark:border-gray-700 overflow-hidden">
          {languages.map(l => (
            <button
              key={l.code}
              onClick={() => { i18n.changeLanguage(l.code); localStorage.setItem('cc_lang', l.code); }}
              className={`px-2.5 py-1.5 text-xs font-medium transition-colors ${
                i18n.language === l.code
                  ? 'bg-accent/20 text-accent'
                  : 'text-gray-500 dark:text-gray-400 hover:text-gray-700 dark:hover:text-gray-200'
              }`}
            >
              {l.label}
            </button>
          ))}
        </div>
        <button
          onClick={() => setTheme(nextTheme[theme])}
          className="p-2 rounded-lg bg-white/80 dark:bg-gray-800/80 backdrop-blur border border-gray-200 dark:border-gray-700 text-gray-500 dark:text-gray-400 hover:text-gray-700 dark:hover:text-gray-200 transition-colors"
        >
          <ThemeIcon size={16} />
        </button>
      </div>

      <div className="w-full max-w-md animate-fade-in">
        <div className="bg-white/90 dark:bg-[rgba(15,15,20,0.9)] backdrop-blur-xl border border-gray-200/50 dark:border-gray-800 rounded-2xl shadow-2xl shadow-black/10 dark:shadow-black/40 p-8">
          {/* Logo */}
          <div className="flex justify-center mb-6">
            <div className="w-14 h-14 rounded-2xl bg-gray-900 dark:bg-white/5 flex items-center justify-center shadow-lg">
              <div className="w-5 h-5 rounded-full bg-accent dark:shadow-[0_0_20px_rgba(66,255,156,0.4)]" />
            </div>
          </div>
          
          <h1 className="text-2xl font-bold text-center text-gray-900 dark:text-white mb-1">{t('login.title')}</h1>
          <p className="text-sm text-center text-gray-500 dark:text-gray-400 mb-8">{t(mode==='setup'?'npc.setup':'login.subtitle')}</p>

          {error && (
            <div className="flex items-center gap-2 text-sm text-red-600 dark:text-red-400 bg-red-50 dark:bg-red-900/20 border border-red-200 dark:border-red-800/50 rounded-lg px-4 py-3 mb-4">
              <AlertCircle size={16} />
              {error}
            </div>
          )}

          <form onSubmit={handleSubmit} className="space-y-4">
            <div className="space-y-1.5">
              <label className="block text-sm font-medium text-gray-700 dark:text-gray-300">{t('login.token')}</label>
              <input
                type="password"
                value={token}
                onChange={(e) => setToken(e.target.value)}
                placeholder="mgmt-secret-xxx"
                className="w-full px-4 py-2.5 text-sm rounded-xl border border-gray-300 dark:border-gray-700 bg-white dark:bg-gray-800/50 text-gray-900 dark:text-white focus:outline-none focus:ring-2 focus:ring-accent/50 focus:border-accent transition-colors placeholder:text-gray-400"
                autoFocus
              />
            </div>
            <div className="space-y-1.5">
              <label className="block text-sm font-medium text-gray-700 dark:text-gray-300">
                {t('login.serverUrl')} <span className="text-gray-400 font-normal">({t('common.optional')})</span>
              </label>
              <input
                type="text"
                value={serverUrl}
                onChange={(e) => setServerUrl(e.target.value)}
                placeholder="http://localhost:9820"
                className="w-full px-4 py-2.5 text-sm rounded-xl border border-gray-300 dark:border-gray-700 bg-white dark:bg-gray-800/50 text-gray-900 dark:text-white focus:outline-none focus:ring-2 focus:ring-accent/50 focus:border-accent transition-colors placeholder:text-gray-400"
              />
            </div>
            <button
              type="submit"
              disabled={loading || !token.trim()}
              className="w-full py-2.5 rounded-xl bg-accent text-black font-semibold text-sm hover:bg-accent-dim transition-colors disabled:opacity-50 disabled:cursor-not-allowed flex items-center justify-center gap-2"
            >
              {loading ? (
                <svg className="animate-spin h-4 w-4" viewBox="0 0 24 24">
                  <circle className="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="4" fill="none"/>
                  <path className="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4z"/>
                </svg>
              ) : (
                <Zap size={16} />
              )}
              {t('login.connect')}
            </button>
            {mode==='setup' && <RegistrationPrompt host={accountHost} />}
          </form>
        </div>
      </div>
    </div>
  );
}
