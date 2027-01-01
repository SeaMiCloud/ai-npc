import api from './client';

export interface NpcStatus {
  received_bytes: number;
  sent_bytes: number;
  account_host: string;
  account: boolean;
  paired: boolean;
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
  account_host?: string;
  account?: boolean;
  identity?: string;
  code?: string;
  enabled: boolean;
  server_addr: string;
  transport: 'tcp' | 'kcp';
  vkey?: string;
}

export const getNpc = () => api.get<NpcStatus>('/npc');
export const saveNpc = (settings: NpcSettings) => api.put<NpcStatus>('/npc', settings.account
  ? { account:true, enabled:settings.enabled, account_host:settings.account_host, identity:settings.identity, code:settings.code }
  : { account:false, enabled:settings.enabled, server_addr:settings.server_addr, transport:settings.transport, vkey:settings.vkey });
export const startNpc = () => api.post<NpcStatus>('/npc/start');
export const stopNpc = () => api.post<NpcStatus>('/npc/stop');

export type BindingStep = {confirm: '' | 'phone' | 'email'};
export type BindingResult = BindingStep | {session:string; status:NpcStatus} | {local:true; status:NpcStatus};
export const requestBindingCode = (account_host:string, account:string, confirm:boolean) =>
  api.post<BindingStep>('/npc/code', {account_host, account, confirm});
export const loginAndBind = (account_host:string, account:string, code:string, confirm:boolean, enabled:boolean) =>
  api.post<BindingResult>('/npc/login', {account_host, account, code, confirm, enabled});
