import { create } from 'zustand';
import { api, isLocalSession } from '@/api/client';
import { gatewayBase } from '@/gateway';

const storage = gatewayBase ? sessionStorage : localStorage;

interface AuthState {
  token: string;
  serverUrl: string;
  isAuthenticated: boolean;
  login: (token: string, serverUrl?: string) => void;
  logout: () => void;
  init: () => void;
}

export const useAuthStore = create<AuthState>((set) => ({
  token: '',
  serverUrl: '',
  isAuthenticated: false,
  login: (token: string, serverUrl?: string) => {
    api.setToken(token);
    storage.removeItem(gatewayBase + 'cc_token');
    sessionStorage.removeItem(gatewayBase + 'cc_token');
    (token.startsWith('npc-session-') || isLocalSession(token) ? sessionStorage : storage).setItem(gatewayBase + 'cc_token', token);
    if (serverUrl) storage.setItem(gatewayBase + 'cc_server_url', serverUrl);
    set({ token, serverUrl: serverUrl || '', isAuthenticated: true });
  },
  logout: () => {
    if (api.getToken().startsWith('npc-session-') || isLocalSession(api.getToken())) {
      void fetch(gatewayBase + '/api/v1/auth/logout', {method:'POST', headers:{ Authorization:'Bearer '+api.getToken() }, keepalive:true}).catch(() => {});
    }
    api.setToken('');
    sessionStorage.removeItem(gatewayBase + 'cc_token');
    storage.removeItem(gatewayBase + 'cc_token');
    storage.removeItem(gatewayBase + 'cc_server_url');
    set({ token: '', serverUrl: '', isAuthenticated: false });
  },
  init: () => {
    const token = sessionStorage.getItem(gatewayBase + 'cc_token') || storage.getItem(gatewayBase + 'cc_token') || '';
    const serverUrl = storage.getItem(gatewayBase + 'cc_server_url') || '';
    if (token) {
      api.setToken(token);
      set({ token, serverUrl, isAuthenticated: true });
    }
  },
}));
