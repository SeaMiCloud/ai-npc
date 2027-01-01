import { gatewayBase } from '@/gateway';
const API_BASE = gatewayBase + '/api/v1';

export const isLocalSession = (token:string) => token.startsWith('npc-local-');
type UnauthorizedHandler = () => void;

class ApiClient {
  private token: string = '';
  private onUnauthorized?: UnauthorizedHandler;

  setToken(token: string) {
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
    let url = `${API_BASE}${path}`;
    if (params) {
      const qs = new URLSearchParams(params).toString();
      if (qs) url += `?${qs}`;
    }
    for (let attempt = 0; ; attempt++) {
      const controller = method === 'GET' ? new AbortController() : undefined;
      const timeout = controller ? setTimeout(() => controller.abort(), 25000) : undefined;
      try {
        const sentToken = this.token;
        return await this.readResponse<T>(await fetch(url, {
          method,
          headers: this.headers(),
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
    if (res.status === 401 && this.onUnauthorized) {
      // Do not clear a newer login when an earlier request finishes late.
      if (sentToken && sentToken === this.token &&
          (!isLocalSession(sentToken) || res.headers.get('X-AI-NPC-Auth') === 'invalid')) {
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
    const res = await fetch(`${API_BASE}${path}`, { headers: h });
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
