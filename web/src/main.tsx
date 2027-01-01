import {bridgeApp, lastMode, savedServer, readBridgeToken, serviceOrigin, validateBridge, forgetToken} from '@/profiles';
import { ssoMarker, startSSO, returnToGateway, accountCenter } from '@/sso';
import { gatewayBase } from '@/gateway';
import React from 'react';
import ReactDOM from 'react-dom/client';
import { BrowserRouter } from 'react-router-dom';
import App from './App';
import './index.css';
import i18n from './i18n';
import { useAuthStore } from './store/auth';
import { useThemeStore } from './store/theme';
import { api } from './api/client';

async function initializeAuth() {
  const auth = useAuthStore.getState();
  if (bridgeApp) {
    if (location.pathname !== '/bridge-ui/login' && lastMode()==='token' && savedServer()) {
      try {
        const origin=serviceOrigin(savedServer());
        const secret=await readBridgeToken(origin);
        if (secret) {
          await validateBridge(origin,secret);
          auth.login(secret,origin);
        }
      } catch (err) {
        const invalid=err instanceof Error && err.message==='invalid';
        if (invalid) await forgetToken().catch(()=>{});
        sessionStorage.setItem('npc.bridge.failure',invalid?'invalid':'network');
      }
    }
    return;
  }
  const fragment = new URLSearchParams(window.location.hash.slice(1));
  const ticket = fragment.get('npc-local');
  if (ticket !== null) {
    history.replaceState(history.state, '', location.pathname + location.search);
    if (!gatewayBase && location.origin === 'http://127.0.0.1:' + location.port && /^[A-Z2-7]{26,64}$/.test(ticket)) {
      try {
        const response = await fetch('/api/v1/auth/local/exchange', {
          method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({ticket}),
          cache:'no-store', redirect:'error', signal:AbortSignal.timeout(6000),
        });
        if (response.ok) {
          const reply = await response.json();
          if (reply.ok && typeof reply.data?.session === 'string' && reply.data.session.startsWith('npc-local-')) {
            auth.login(reply.data.session);
            return;
          }
        }
      } catch { /* Fall back to the existing session or regular login. */ }
    }
  }
  try {
    if (await startSSO()) {
      auth.login(ssoMarker);
      return;
    }
  } catch {
    const root = document.getElementById('root')!;
    const msg = document.createElement('p');
    msg.textContent = i18n.t('npc.ssoFailed');
    const retry = document.createElement('button');
    retry.textContent = i18n.t('setup.retry');
    retry.className='rounded-lg bg-accent px-5 py-3 text-black';
    retry.onclick = () => location.reload();
    root.className='min-h-screen flex flex-col justify-center items-center gap-5 p-6 text-center dark:text-white dark:bg-gray-950';
    root.replaceChildren(msg, retry);
    if (accountCenter()) {
      const center = document.createElement('a');
      center.href = accountCenter();
      center.textContent = i18n.t('npc.manageGateway');
      center.className='underline';
      root.append(center);
    }
    return false;
  }
  auth.init();
}

useThemeStore.getState().init();

api.setOnUnauthorized(() => {
  if (api.getToken() === ssoMarker) returnToGateway();
  else useAuthStore.getState().logout();
});

void initializeAuth().then(ready => {
  if (ready === false) return;
  ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <BrowserRouter basename={bridgeApp ? '/bridge-ui' : gatewayBase || '/'}>
      <App />
    </BrowserRouter>
  </React.StrictMode>,
  );
});
