import { gatewayBase } from '@/gateway';
import i18n from '@/i18n';

// A UI marker only. Authorization requires the HttpOnly gateway cookie and a
// second, server-only context delivered through the bound device tunnel.
export const ssoMarker = 'npc-session-sso';
let home = '';
let signingOut = false;

export function accountCenter() {
  return home ? home + '/?manage=1' : gatewayBase ? '/?manage=1' : '';
}

function request(path: string) {
  return fetch(gatewayBase + '/api/v1/auth/sso' + path, {
    method: 'POST', headers: {'Content-Type':'application/json'}, body: '{}',
    signal: AbortSignal.timeout(14000), redirect: 'error', cache: 'no-store',
  });
}

export async function startSSO(): Promise<boolean> {
  if (location.protocol !== 'https:') return false;
  let response: Response;
  try {
    response = await request('');
  } catch {
    if (!gatewayBase) return false;
    throw Error('gateway unavailable');
  }
  const host = response.headers.get('X-AIC-Gateway');
  // Older gateways and direct connections retain their own login mechanisms.
  if (!host || !/^[a-z0-9.-]+$/i.test(host) || response.status === 409) return false;
  home = gatewayBase ? location.origin : 'https://' + host;
  if (response.status === 503) { location.replace(home + "/?manage=1"); return new Promise<never>(() => {}); }
  if (response.status === 401) {
    location.replace(home + '/');
    return new Promise<never>(() => {});
  }
  if (!response.ok) throw Error('gateway authorization unavailable');
  const reply = await response.json();
  if (!reply.ok || reply.data?.sso !== true) throw Error('invalid gateway response');
  return true;
}

export function returnToGateway() {
  if (!signingOut && home) location.replace(home + '/');
}

export async function endSSO() {
  if (signingOut || !home) return;
  signingOut = true;
  try {
    const response = await request('/logout');
    if (response.status !== 401 && (!response.ok || !(await response.json()).ok)) throw Error();
    location.replace(home + '/');
  } catch {
    signingOut = false;
    window.alert(i18n.t('npc.ssoLogoutFailed'));
  }
}
