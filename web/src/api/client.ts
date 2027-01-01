import { gatewayBase } from '@/gateway';
import { ssoMarker } from '@/sso';
import {bridgeApp} from '@/profiles';

export const isLocalSession = (token:string) => token.startsWith('npc-local-');
type UnauthorizedHandler = () => void;

class ApiClient {
  private token: string = '';
  private endpoint = '';
  private apiBase() {
    if (bridgeApp && !this.endpoint) throw new ApiError('No bridge server selected',400);
    return (this.endpoint || gatewayBase) + '/api/v1';
  }

  socketUrl(path: string) {
    if (!path.startsWith('/') || path.startsWith('//') || path.includes('\\')) throw Error('Invalid bridge path');
    const url=new URL(this.endpoint || window.location.origin);
    url.protocol=url.protocol==='https:'?'wss:':'ws:';
    url.pathname=(this.endpoint ? '' : gatewayBase)+path;
    return url.toString();
  }
  private onUnauthorized?: UnauthorizedHandler;

  setToken(token: string, endpoint = '') {
    this.endpoint = endpoint;
    this.token = token;
  }

  getToken(): string {
    return this.token;
  }

  setOnUnauthorized(handler: UnauthorizedHandler) {
    this.onUnauthorized = handler;
  }

  private headers(): HeadersInit {
    const h: HeadersInit = { 'Content-Type': 'application/json' };
    if (this.token) h['Authorization'] = `Bearer ${this.token}`;
    return h;
  }

  async request<T = any>(method: string, path: string, body?: any, params?: Record<string, string>): Promise<T> {
    let url = this.apiBase()+path;
    if (params) {
      const qs = new URLSearchParams(params).toString();
      if (qs) url += `?${qs}`;
    }
    const endpoint=this.endpoint;
    const sentToken=this.token;
    for (let attempt = 0; ; attempt++) {
      if (endpoint!==this.endpoint || sentToken!==this.token) throw new ApiError('Session changed',401);
      const controller = method === 'GET' || (method === 'POST' && path === '/power') ? new AbortController() : undefined;
      const timeout = controller ? setTimeout(() => controller.abort(), 25000) : undefined;
      try {
        return await this.readResponse<T>(await fetch(url, {
          method,
          headers: this.headers(),
          ...(endpoint ? {credentials:'omit' as const,redirect:'error' as const,referrerPolicy:'no-referrer' as const} : {}),
          body: body ? JSON.stringify(body) : undefined,
          signal: controller?.signal,
        }), sentToken);
      } catch (error) {
        const retry = error instanceof ApiError ? [502,503,504].includes(error.status)
          : error instanceof TypeError || controller?.signal.aborted;
        if (method !== 'GET' || attempt || !retry) throw error;
        await new Promise(resolve => setTimeout(resolve, 650));
      } finally {
        clearTimeout(timeout);
      }
    }
  }

  private checkAuth(res: Response, sentToken: string) {
    if (res.status === 503 && sentToken === ssoMarker && sentToken === this.token && res.headers.has('X-AIC-Gateway')) { this.onUnauthorized?.(); }
    if (res.status === 401 && this.onUnauthorized) {
      // Do not clear a newer login when an earlier request finishes late.
      if (sentToken && sentToken === this.token &&
          ((!isLocalSession(sentToken) && sentToken!==ssoMarker) || res.headers.get('X-AI-NPC-Auth') === 'invalid' || (sentToken===ssoMarker && res.headers.has('X-AIC-Gateway')))) {
        this.onUnauthorized();
      }
      throw new ApiError('Unauthorized', 401);
    }
  }

  private async readResponse<T>(res: Response, sentToken: string): Promise<T> {
    this.checkAuth(res, sentToken);
    const text = await res.text();
    let json;
    try {
      json = JSON.parse(text);
    } catch {
      const status = res.ok ? 502 : res.status;
      throw new ApiError(`HTTP ${status} · ${res.statusText && !res.ok ? res.statusText : 'Invalid API response'}`, status);
    }
    if (!json || typeof json !== 'object') throw new ApiError('Invalid API response', 502);
    if (!json.ok) {
      throw new ApiError(json.error || 'Unknown error', res.status);
    }
    return json.data as T;
  }

  get<T = any>(path: string, params?: Record<string, string>) { return this.request<T>('GET', path, undefined, params); }
  post<T = any>(path: string, body?: any) { return this.request<T>('POST', path, body); }
  put<T = any>(path: string, body?: any) { return this.request<T>('PUT', path, body); }
  patch<T = any>(path: string, body?: any) { return this.request<T>('PATCH', path, body); }
  delete<T = any>(path: string) { return this.request<T>('DELETE', path); }

  /** Fetch raw text (non-JSON) from an API endpoint. */
  async raw(path: string): Promise<string> {
    const h: HeadersInit = {};
    if (this.token) h['Authorization'] = `Bearer ${this.token}`;
    const sentToken = this.token;
    const res = await fetch(this.apiBase()+path, { headers: h, ...(this.endpoint ? {credentials:'omit' as const,redirect:'error' as const,referrerPolicy:'no-referrer' as const} : {}) });
    this.checkAuth(res, sentToken);
    if (!res.ok) throw new ApiError(res.statusText, res.status);
    return res.text();
  }
}

export class ApiError extends Error {
  constructor(message: string, public status: number) {
    super(message);
    this.name = 'ApiError';
  }
}

export const api = new ApiClient();
export default api;
