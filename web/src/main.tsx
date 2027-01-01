import { gatewayBase } from '@/gateway';
import React from 'react';
import ReactDOM from 'react-dom/client';
import { BrowserRouter } from 'react-router-dom';
import App from './App';
import './index.css';
import './i18n';
import { useAuthStore } from './store/auth';
import { useThemeStore } from './store/theme';
import { api } from './api/client';

async function initializeAuth() {
  const auth = useAuthStore.getState();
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
  auth.init();
}

useThemeStore.getState().init();

api.setOnUnauthorized(() => {
  useAuthStore.getState().logout();
});

void initializeAuth().then(() => ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <BrowserRouter basename={gatewayBase || '/'}>
      <App />
    </BrowserRouter>
  </React.StrictMode>,
));
