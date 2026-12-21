import api from './client';

export interface NpcStatus {
  enabled: boolean;
  configured: boolean;
  running: boolean;
  server_addr: string;
  transport: 'tcp' | 'kcp';
  vkey_set: boolean;
  state?: 'stopped' | 'connecting' | 'connected' | 'reconnecting';
  last_error?: string;
  local_service_port: number;
}

export interface NpcSettings {
  enabled: boolean;
  server_addr: string;
  transport: 'tcp' | 'kcp';
  vkey?: string;
}

export const getNpc = () => api.get<NpcStatus>('/npc');
export const saveNpc = (settings: NpcSettings) => api.put<NpcStatus>('/npc', settings);
export const startNpc = () => api.post<NpcStatus>('/npc/start');
export const stopNpc = () => api.post<NpcStatus>('/npc/stop');
