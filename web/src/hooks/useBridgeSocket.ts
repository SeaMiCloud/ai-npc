import { gatewayBase } from '@/gateway';
import { useEffect, useRef, useCallback, useState } from 'react';
import api from '@/api/client';

export type BridgeIncoming =
  | { type: 'register_ack'; ok: boolean; error?: string }
  | { type: 'reply'; session_key: string; reply_ctx: string; content: string; format?: string }
  | { type: 'reply_stream'; session_key: string; reply_ctx: string; delta: string; full_text: string; preview_handle?: string; done: boolean }
  | { type: 'card'; session_key: string; reply_ctx: string; card: any }
  | { type: 'buttons'; session_key: string; reply_ctx: string; content: string; buttons: { text: string; data: string }[][] }
  | { type: 'typing_start'; session_key: string }
  | { type: 'typing_stop'; session_key: string }
  | { type: 'preview_start'; ref_id: string; session_key: string; reply_ctx: string; content: string }
  | { type: 'update_message'; session_key: string; preview_handle: string; content: string }
  | { type: 'delete_message'; session_key: string; preview_handle: string }
  | { type: 'error'; code: string; message: string }
  | { type: 'pong'; ts: number }
  | { type: string; [key: string]: any };

export interface BridgeConfig {
  port: number;
  path: string;
}

export interface BridgeConfigResult {
  config: BridgeConfig | null;
  unavailable?: 'disabled' | 'start-failed' | 'management-error';
  detail?: string;
}

export type BridgeStatus = 'connecting' | 'registering' | 'connected' | 'disconnected' | 'error';

export interface UseBridgeSocketOptions {
  bridgeCfg: BridgeConfig | null;
  platformName?: string;
  sessionKey: string;
  projectName?: string;
  onMessage: (msg: BridgeIncoming) => void;
}

export function useBridgeSocket({ bridgeCfg, platformName = 'web', sessionKey, projectName, onMessage }: UseBridgeSocketOptions) {
  const wsRef = useRef<WebSocket | null>(null);
  const onMessageRef = useRef(onMessage);
  onMessageRef.current = onMessage;
  const instanceRef = useRef<string | null>(null);
  const [status, setStatus] = useState<BridgeStatus>('disconnected');

  const send = useCallback((data: Record<string, any>) => {
    if (wsRef.current?.readyState === WebSocket.OPEN) {
      wsRef.current.send(JSON.stringify(data));
    }
  }, []);

  const sendMessage = useCallback((content: string) => {
    send({
      type: 'message',
      msg_id: `web-${Date.now()}`,
      session_key: sessionKey,
      user_id: 'web-admin',
      user_name: 'Web Admin',
      content,
      reply_ctx: sessionKey,
      project: projectName || '',
    });
  }, [send, sessionKey, projectName]);

  const sendCardAction = useCallback((action: string) => {
    send({
      type: 'card_action',
      session_key: sessionKey,
      action,
      reply_ctx: sessionKey,
      project: projectName || '',
    });
  }, [send, sessionKey, projectName]);

  const sendPreviewAck = useCallback((refId: string, handle: string) => {
    send({ type: 'preview_ack', ref_id: refId, preview_handle: handle });
  }, [send]);

  const path = bridgeCfg?.path;
  useEffect(() => {
    if (!path) {
      setStatus('disconnected');
      return;
    }

    // Keep the same identity through reconnects and distinguish other pages
    // using the same logical platform and session keys.
    const instanceId = instanceRef.current ??= Array.from(
      crypto.getRandomValues(new Uint32Array(4)),
      value => value.toString(16).padStart(8, '0'),
    ).join('');
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const wsUrl = `${proto}//${window.location.host}${gatewayBase}${path}`;

    let ws: WebSocket | undefined;
    let reconnectTimer: ReturnType<typeof setTimeout> | undefined;
    let pingTimer: ReturnType<typeof setInterval> | undefined;
    let alive = true;

    const connect = async () => {
      if (!alive) return;
      setStatus('connecting');
      let socket: WebSocket;
      try {
        const { ticket } = await api.post<{ ticket: string }>('/bridge/ticket');
        if (!alive) return;
        socket = new WebSocket(wsUrl + '?ticket=' + encodeURIComponent(ticket));
      } catch {
        if (alive) {
          setStatus('error');
          reconnectTimer = setTimeout(connect, 5000);
        }
        return;
      }
      ws = socket;
      wsRef.current = socket;
      const current = () => alive && wsRef.current === socket;

      socket.onopen = () => {
        if (!current()) return;
        setStatus('registering');
        socket.send(JSON.stringify({
          type: 'register',
          platform: platformName,
          instance_id: instanceId,
          capabilities: ['text', 'card', 'buttons', 'typing', 'update_message', 'preview', 'reconstruct_reply'],
          metadata: { version: '1.0.0', description: 'Web Admin Dashboard' },
        }));
      };

      socket.onmessage = (evt) => {
        if (!current()) return;
        try {
          const msg = JSON.parse(evt.data) as BridgeIncoming;
          if (msg.type === 'register_ack') {
            if (msg.ok) {
              setStatus('connected');
              clearInterval(pingTimer);
              pingTimer = setInterval(() => {
                if (current() && socket.readyState === WebSocket.OPEN) {
                  socket.send(JSON.stringify({ type: 'ping', ts: Date.now() }));
                }
              }, 25000);
            } else {
              setStatus('error');
            }
          }
          onMessageRef.current(msg);
        } catch { /* ignore parse errors */ }
      };

      socket.onclose = () => {
        if (!current()) return;
        setStatus('disconnected');
        wsRef.current = null;
        clearInterval(pingTimer);
        reconnectTimer = setTimeout(connect, 3000);
      };

      socket.onerror = () => {
        if (current()) setStatus('error');
      };
    };

    connect();

    return () => {
      alive = false;
      clearTimeout(reconnectTimer);
      clearInterval(pingTimer);
      if (wsRef.current === ws) wsRef.current = null;
      ws?.close();
    };
  }, [path, platformName]);

  return { status, send, sendMessage, sendCardAction, sendPreviewAck };
}

// Fetch bridge config from the management API status endpoint.
export async function fetchBridgeConfig(): Promise<BridgeConfigResult> {
  try {
    const status = await api.get<any>('/status');
    if (!status.bridge?.enabled) return { config: null, unavailable: 'disabled' };
    if (!status.bridge.listening) {
      return { config: null, unavailable: 'start-failed', detail: status.bridge.last_error || '' };
    }
    return {
      config: {
        port: status.bridge.port,
        path: status.bridge.path,
      },
    };
  } catch {
    return { config: null, unavailable: 'management-error' };
  }
}
