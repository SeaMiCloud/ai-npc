import { useEffect, useState, useRef, useCallback } from 'react';
import { useTranslation } from 'react-i18next';
import { useParams, Link } from 'react-router-dom';
import {
  ArrowLeft, Send, User, Bot, Circle, WifiOff,
  Copy, Check, FileText, Image as ImageIcon, Loader2,
  Slash, FolderOpen, List, Plus, Square, Brain, Shield, X,
} from 'lucide-react';
import { Badge, Button } from '@/components/ui';
import {
  bindExternalSession, createSession, getSession, interruptExternalSession, listSessions, readExternalSession, resumeDesktopSession,
  type ExternalSessionBinding, type ExternalTurnActivity, type Session, type SessionDetail,
} from '@/api/sessions';
import { getProject, type ProjectDetail } from '@/api/projects';
import {
  useBridgeSocket, fetchBridgeConfig,
  type BridgeConfigResult, type BridgeIncoming, type BridgeStatus,
} from '@/hooks/useBridgeSocket';
import CommandPalette, { type SlashCommand, slashCommands } from './CommandPalette';
import SessionDrawer from './SessionDrawer';
import ExternalSessionPicker from './ExternalSessionPicker';
import { MobileActivity, MobileChatToolbar } from './MobileChatControls';
import SharedModelPicker from './SharedModelPicker';
import CommandResultPanel, { type CommandResult } from './CommandResultPanel';
import Markdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import rehypeHighlight from 'rehype-highlight';
import { cn } from '@/lib/utils';

// ── Markdown renderers ───────────────────────────────────────

function CopyButton({ code }: { code: string }) {
  const [copied, setCopied] = useState(false);
  const handleCopy = () => {
    navigator.clipboard.writeText(code);
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };
  return (
    <button
      onClick={handleCopy}
      className="absolute top-2 right-2 p-1.5 rounded-md bg-gray-200/80 dark:bg-gray-700/80 hover:bg-gray-300 dark:hover:bg-gray-600 text-gray-500 dark:text-gray-400 opacity-0 group-hover:opacity-100 transition-opacity z-10"
    >
      {copied ? <Check size={12} /> : <Copy size={12} />}
    </button>
  );
}

function PreBlock({ children, ...props }: React.HTMLAttributes<HTMLPreElement>) {
  const codeEl = (children as any)?.props;
  const lang = codeEl?.className?.replace(/^language-/, '') || '';
  const code = typeof codeEl?.children === 'string' ? codeEl.children.replace(/\n$/, '') : '';
  return (
    <div className="not-prose relative group my-4">
      {lang && (
        <div className="absolute top-0 left-0 px-2.5 py-1 text-[10px] font-medium uppercase tracking-wider text-gray-400 dark:text-gray-500 bg-gray-100 dark:bg-gray-800 rounded-tl-lg rounded-br-lg border-b border-r border-gray-200 dark:border-gray-700 font-mono">
          {lang}
        </div>
      )}
      <CopyButton code={code} />
      <pre className="overflow-x-auto rounded-lg bg-[#fafafa] dark:bg-[#0d1117] border border-gray-200 dark:border-gray-700/60 p-4 pt-8 text-[13px] leading-[1.6] font-mono" {...props}>
        {children}
      </pre>
    </div>
  );
}

function InlineCode({ children, className, ...props }: React.HTMLAttributes<HTMLElement>) {
  if (className) return <code className={className} {...props}>{children}</code>;
  return (
    <code className="px-1.5 py-0.5 rounded-md bg-gray-100 dark:bg-gray-800 text-pink-600 dark:text-pink-400 text-[0.875em] font-mono border border-gray-200/60 dark:border-gray-700/40" {...props}>
      {children}
    </code>
  );
}

function RenderMarkdown({ content }: { content: string }) {
  return (
    <div className={cn(
      'prose max-w-none dark:prose-invert',
      'prose-headings:font-semibold prose-headings:tracking-tight',
      'prose-h1:text-xl prose-h1:mt-5 prose-h1:mb-3 prose-h1:pb-1.5 prose-h1:border-b prose-h1:border-gray-200 dark:prose-h1:border-gray-700',
      'prose-h2:text-lg prose-h2:mt-5 prose-h2:mb-2',
      'prose-h3:text-base prose-h3:mt-4 prose-h3:mb-2',
      'prose-p:my-2.5 prose-p:leading-relaxed',
      'prose-li:my-0.5', 'prose-ul:my-2 prose-ol:my-2',
      'prose-a:text-accent prose-a:no-underline hover:prose-a:underline',
      'prose-strong:text-gray-900 dark:prose-strong:text-white prose-strong:font-semibold',
      'prose-blockquote:border-l-[3px] prose-blockquote:border-accent/40 prose-blockquote:bg-accent/[0.03] prose-blockquote:rounded-r-lg prose-blockquote:py-0.5 prose-blockquote:px-4 prose-blockquote:my-3 prose-blockquote:not-italic prose-blockquote:text-gray-600 dark:prose-blockquote:text-gray-300',
      'prose-hr:my-5 prose-hr:border-gray-200 dark:prose-hr:border-gray-700',
      'prose-table:text-sm prose-th:bg-gray-50 dark:prose-th:bg-gray-800 prose-th:px-3 prose-th:py-2 prose-td:px-3 prose-td:py-2',
      'prose-img:rounded-lg prose-img:shadow-sm',
    )}>
      <Markdown remarkPlugins={[remarkGfm]} rehypePlugins={[rehypeHighlight]} components={{ pre: PreBlock as any, code: InlineCode as any }}>
        {content}
      </Markdown>
    </div>
  );
}

// ── Chat message types ───────────────────────────────────────

interface ChatMsg {
  id: string;
  role: 'user' | 'assistant' | 'system';
  content: string;
  format?: 'text' | 'markdown' | 'card' | 'buttons' | 'image' | 'file';
  card?: any;
  buttons?: { text: string; data: string }[][];
  imageUrl?: string;
  fileName?: string;
  fileSize?: number;
  streaming?: boolean;
  timestamp?: string;
}

// ── Helpers ──────────────────────────────────────────────────

function parseListItemText(text: string): { cmd: string; desc: string } {
  const m = text.match(/^\*\*(.+?)\*\*\s*(.*)/);
  if (m) return { cmd: m[1], desc: m[2] };
  const sp = text.indexOf(' ');
  if (sp > 0) return { cmd: text.slice(0, sp), desc: text.slice(sp + 1) };
  return { cmd: text, desc: '' };
}

function InlineMd({ text }: { text: string }) {
  const parts = text.split(/(\*\*[^*]+\*\*)/g);
  return (
    <>
      {parts.map((p, i) =>
        p.startsWith('**') && p.endsWith('**')
          ? <strong key={i} className="font-semibold text-gray-900 dark:text-white">{p.slice(2, -2)}</strong>
          : <span key={i}>{p}</span>
      )}
    </>
  );
}

// ── Card renderer (flat, clean style for in-stream cards) ────

function CardBlock({ card, onAction }: { card: any; onAction: (v: string) => void }) {
  if (!card) return null;
  return (
    <div className="space-y-3">
      {card.header?.title && (
        <div className="text-sm font-semibold text-gray-900 dark:text-white">{card.header.title}</div>
      )}
      {card.elements?.map((el: any, i: number) => (
        <CardElement key={i} el={el} onAction={onAction} />
      ))}
    </div>
  );
}

function CardElement({ el, onAction }: { el: any; onAction: (v: string) => void }) {
  if (el.type === 'markdown') return <RenderMarkdown content={el.content} />;
  if (el.type === 'divider') return <div className="border-t border-gray-200/60 dark:border-gray-700/40" />;
  if (el.type === 'note') return <p className="text-[11px] text-gray-400 dark:text-gray-500">{el.text}</p>;
  if (el.type === 'actions') {
    return (
      <div className="flex flex-wrap gap-2">
        {el.buttons?.map((btn: any, j: number) => (
          <button key={j} onClick={() => onAction(btn.value)} className={cn(
            'px-3 py-1.5 rounded-lg text-xs font-medium transition-all duration-150',
            btn.btn_type === 'primary' ? 'bg-accent text-black hover:bg-accent-dim shadow-sm' :
            btn.btn_type === 'danger' ? 'bg-red-500/10 text-red-600 dark:text-red-400 hover:bg-red-500/20' :
            'bg-gray-100 dark:bg-gray-800 text-gray-600 dark:text-gray-300 hover:bg-gray-200 dark:hover:bg-gray-700',
          )}>
            {btn.text}
          </button>
        ))}
      </div>
    );
  }
  if (el.type === 'list_item') {
    const parsed = parseListItemText(el.text);
    const isCommand = parsed.cmd.startsWith('/');
    return (
      <button
        onClick={() => onAction(el.btn_value)}
        className="w-full flex items-center gap-3 py-2 text-left group"
      >
        {isCommand ? (
          <>
            <code className="shrink-0 w-20 text-xs font-mono font-medium text-accent">{parsed.cmd}</code>
            <span className="flex-1 text-sm text-gray-500 dark:text-gray-400 truncate">{parsed.desc}</span>
          </>
        ) : (
          <span className="flex-1 text-sm text-gray-700 dark:text-gray-300 truncate min-w-0">
            <InlineMd text={el.text} />
          </span>
        )}
        <span className={cn(
          'shrink-0 px-2 py-0.5 rounded-md text-[11px] font-medium transition-all',
          el.btn_type === 'primary'
            ? 'bg-accent/15 text-accent group-hover:bg-accent/25'
            : 'text-gray-400 dark:text-gray-500 bg-gray-100 dark:bg-gray-800 group-hover:bg-accent/15 group-hover:text-accent',
        )}>
          {el.btn_text}
        </span>
      </button>
    );
  }
  if (el.type === 'select') {
    return (
      <select
        defaultValue={el.init_value}
        onChange={(e) => onAction(e.target.value)}
        className="w-full px-3 py-2 text-sm rounded-lg border border-gray-200 dark:border-gray-700 bg-white dark:bg-gray-800/80 text-gray-900 dark:text-white focus:outline-none focus:ring-2 focus:ring-accent/40"
      >
        {el.options?.map((opt: any, j: number) => (
          <option key={j} value={opt.value}>{opt.text}</option>
        ))}
      </select>
    );
  }
  return null;
}

function ButtonsBlock({ content, buttons, onAction }: { content: string; buttons: { text: string; data: string }[][]; onAction: (v: string) => void }) {
  return (
    <div className="space-y-3">
      <RenderMarkdown content={content} />
      {buttons.map((row, i) => (
        <div key={i} className="flex flex-wrap gap-2">
          {row.map((btn, j) => (
            <button key={j} onClick={() => onAction(btn.data)} className="px-3 py-1.5 rounded-lg text-xs font-medium bg-accent text-black hover:bg-accent-dim transition-colors">
              {btn.text}
            </button>
          ))}
        </div>
      ))}
    </div>
  );
}

function FileBlock({ name, size }: { name: string; size?: number }) {
  return (
    <div className="flex items-center gap-2 px-3 py-2 rounded-lg bg-gray-50 dark:bg-gray-800 border border-gray-200 dark:border-gray-700">
      <FileText size={16} className="text-gray-400 shrink-0" />
      <div className="min-w-0">
        <div className="text-sm font-medium text-gray-900 dark:text-white truncate">{name}</div>
        {size !== undefined && <div className="text-xs text-gray-400">{(size / 1024).toFixed(1)} KB</div>}
      </div>
    </div>
  );
}

function ImageBlock({ url }: { url: string }) {
  return <img src={url} alt="" className="max-w-sm rounded-lg border border-gray-200 dark:border-gray-700 shadow-sm" />;
}

function StatusBadge({ status }: { status: BridgeStatus }) {
  const { t } = useTranslation();
  if (status === 'connected') {
    return (
      <span className="flex items-center gap-1 text-[10px] text-emerald-600 dark:text-emerald-400 bg-emerald-50 dark:bg-emerald-900/20 px-1.5 py-0.5 rounded-full">
        <Circle size={5} className="fill-current" /> {t('sessions.bridgeConnected')}
      </span>
    );
  }
  if (status === 'connecting' || status === 'registering') {
    return (
      <span className="flex items-center gap-1 text-[10px] text-yellow-600 dark:text-yellow-400 bg-yellow-50 dark:bg-yellow-900/20 px-1.5 py-0.5 rounded-full">
        <Loader2 size={9} className="animate-spin" /> {t('sessions.bridgeConnecting')}
      </span>
    );
  }
  return (
    <span className="flex items-center gap-1 text-[10px] text-gray-400 bg-gray-100 dark:bg-gray-800 px-1.5 py-0.5 rounded-full">
      <WifiOff size={9} /> {t('sessions.bridgeDisconnected')}
    </span>
  );
}

function MsgCopyButton({ text }: { text: string }) {
  const [copied, setCopied] = useState(false);
  const handleCopy = () => {
    navigator.clipboard.writeText(text);
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };
  return (
    <button
      onClick={handleCopy}
      className="absolute -bottom-3 right-2 p-1 rounded-md bg-gray-100/90 dark:bg-gray-700/90 hover:bg-gray-200 dark:hover:bg-gray-600 text-gray-400 hover:text-gray-600 dark:hover:text-gray-200 opacity-0 group-hover/msg:opacity-100 transition-opacity shadow-sm"
      title="Copy"
    >
      {copied ? <Check size={12} /> : <Copy size={12} />}
    </button>
  );
}

// ── Main component ───────────────────────────────────────────

export default function ChatView({ mobile = false }: { mobile?: boolean }) {
  const { t } = useTranslation();
  const { name: projectName, sessionId } = useParams<{ name: string; sessionId?: string }>();

  // Session state
  const [sessions, setSessions] = useState<Session[]>([]);
  const [externalMode, setExternalMode] = useState(false);
  const [externalSession, setExternalSession] = useState<ExternalSessionBinding>();
  const [externalProjectName, setExternalProjectName] = useState('');
  const [externalBusy, setExternalBusy] = useState(false);
  const [externalActivity, setExternalActivity] = useState<ExternalTurnActivity[]>([]);
  const [initialDirectory, setInitialDirectory] = useState<string>();
  const [currentSession, setCurrentSession] = useState<SessionDetail | null>(null);
  const [messages, setMessages] = useState<ChatMsg[]>([]);
  const [input, setInput] = useState('');
  const [sending, setSending] = useState(false);
  const [loading, setLoading] = useState(true);
  const [typing, setTyping] = useState(false);
  const [turnStarted, setTurnStarted] = useState(false);
  const [projectStatus, setProjectStatus] = useState<{ key: string; detail: ProjectDetail }>();
  const [creatingSession, setCreatingSession] = useState(false);
  const [actionError, setActionError] = useState('');
  const [applicationDisabled, setApplicationDisabled] = useState(false);
  const [bridgeAvailability, setBridgeAvailability] = useState<BridgeConfigResult>({ config: null, unavailable: 'disabled' });
  const bridgeCfg = bridgeAvailability.config;
  // Whether the user explicitly picked a session from the drawer
  const [userPickedSession, setUserPickedSession] = useState(false);

  // UI state
  const [cmdOpen, setCmdOpen] = useState(false);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [partialHistory, setPartialHistory] = useState(false);
  const [cmdResult, setCmdResult] = useState<CommandResult | null>(null);

  const messagesEnd = useRef<HTMLDivElement>(null);
  const previewHandleCounter = useRef(0);
  const cmdBtnRef = useRef<HTMLButtonElement>(null);
  const sessionKeyRef = useRef('');
  // Track pending slash command so the next reply can be routed to the panel
  const pendingCmdRef = useRef<string | null>(null);
  // Mirrors cmdResult.command so card-action callbacks can route follow-ups back to the panel
  const cmdPanelRef = useRef<string | null>(null);

  // Web platform uses its own per-project session key by default.
  // Only use the original session's key when the user explicitly switches via the drawer.
  const webSessionKey = projectName ? `bridge:web-admin:${projectName}` : '';
  const sessionKey = externalMode ? (externalSession?.session_key ?? '')
    : currentSession?.status_unknown ? currentSession.id
    : userPickedSession && currentSession?.session_key ? currentSession.session_key : webSessionKey;
  sessionKeyRef.current = sessionKey;

  const showExternalSession = useCallback((result: ExternalSessionBinding, selectedProjectName: string) => {
    setExternalSession(result);
    setExternalProjectName(selectedProjectName || result.thread.cwd.replace(/\\/g, '/').replace(/\/+$|^\/+/, '').split('/').pop() || (projectName ?? ''));
    setExternalActivity([]);
    setExternalBusy(result.thread.busy);
    setCurrentSession(null);
    setUserPickedSession(false);
    pendingCmdRef.current = null;
    setCmdResult(null);
    setActionError('');
    setInput('');
    setMessages((result.thread.history ?? []).map((message, index) => ({
      id: `external-${result.thread.id}-${index}`,
      role: message.role === 'user' ? 'user' : 'assistant',
      content: message.content,
      format: 'markdown',
      timestamp: message.timestamp,
    })));
    setDrawerOpen(false);
  }, [projectName]);

  const selectExternalSession = useCallback(async (id: string, selectedProjectName: string) => {
    if (!projectName) return;
    setLoading(true);
    try {
      showExternalSession(await bindExternalSession(projectName, id), selectedProjectName);
    } finally {
      setLoading(false);
    }
  }, [projectName, showExternalSession]);

  // Load project sessions and auto-select latest
  const fetchData = useCallback(async () => {
    if (!projectName) return;
    setLoading(true);
    try {
      const [project, cfg] = await Promise.all([getProject(projectName, undefined, true), fetchBridgeConfig()]);
      setApplicationDisabled(project.application_enabled === false);
      if (project.application_enabled === false) {
        setDrawerOpen(false);
        return;
      }
      setInitialDirectory(project.work_dir);
      setBridgeAvailability(cfg);
      setExternalMode(project.external_sessions === true);
      if (project.external_sessions) {
        setExternalSession(undefined);
        setExternalProjectName('');
        setExternalActivity([]);
        setCurrentSession(null);
        setMessages([]);
        if (sessionId) await selectExternalSession(sessionId, '');
        else setDrawerOpen(true);
        return;
      }
      const { sessions: allSessions, partial } = await listSessions(projectName);
      setPartialHistory(Boolean(partial));
      if (!sessionId && project.desktop_history && (partial || allSessions.some(s=>s.desktop_project))) setDrawerOpen(true);
      const sorted = (allSessions || []).sort(
        (a, b) => (b.updated_at || b.created_at || '').localeCompare(a.updated_at || a.created_at || ''),
      );
      setSessions(sorted);

      const latest = sessionId ? { id: sessionId } : sorted.find(session => session.active && (
        session.session_key === webSessionKey || session.session_key.startsWith(`${webSessionKey}:`)
      ));
      setUserPickedSession(Boolean(latest));
      if (latest) {
        const detail = await getSession(projectName, latest.id, 200);
        setCurrentSession(detail);
        if (detail.history) {
          setMessages(detail.history.map((h, i) => ({
            id: `hist-${i}`,
            role: h.role as 'user' | 'assistant',
            content: h.content,
            format: 'markdown',
            timestamp: h.timestamp,
          })));
        }
      } else {
        setCurrentSession(null);
        setMessages([]);
      }
    } catch (failure) {
      setActionError(failure instanceof Error ? failure.message : t('chat.sessionActionFailed'));
    } finally {
      setLoading(false);
    }
  }, [projectName, sessionId, webSessionKey, selectExternalSession, t]);

  useEffect(() => { void fetchData(); }, [fetchData]);

  useEffect(() => {
    if (!projectName) return;
    let active = true;
    const refreshAvailability = () => {
      void getProject(projectName).then(project => {
        if (active && (project.application_enabled === false) !== applicationDisabled) void fetchData();
      }).catch(() => {});
    };
    window.addEventListener('focus', refreshAvailability);
    return () => {
      active = false;
      window.removeEventListener('focus', refreshAvailability);
    };
  }, [applicationDisabled, fetchData, projectName]);

  // Keep ref in sync with cmdResult so callbacks avoid stale closures
  useEffect(() => {
    cmdPanelRef.current = cmdResult?.command ?? null;
  }, [cmdResult]);

  // Switch to a different session (user explicitly chose from drawer)
  const switchToSession = useCallback(async (s: Session, resume = false) => {
    if (!projectName) return;
    setDrawerOpen(false);
    setActionError('');
    setLoading(true);
    try {
      const detail = resume ? await resumeDesktopSession(projectName, s.id) : await getSession(projectName, s.id, 200);
      setCurrentSession(detail);
      setUserPickedSession(true);
      pendingCmdRef.current = null;
      setCmdResult(null);
      if (detail.history) {
        setMessages(detail.history.map((h, i) => ({
          id: `hist-${i}`,
          role: h.role as 'user' | 'assistant',
          content: h.content,
          format: 'markdown',
          timestamp: h.timestamp,
        })));
      } else {
        setMessages([]);
      }
    } catch {
      setActionError(t('chat.sessionActionFailed'));
    } finally {
      setLoading(false);
    }
  }, [projectName, t]);

  // Handle bridge incoming messages — only process messages for the current session
  const handleBridgeMessage = useCallback((msg: BridgeIncoming) => {
    const msgKey = (msg as any).session_key;
    if (msgKey && sessionKeyRef.current && msgKey !== sessionKeyRef.current) {
      return;
    }

    // If a slash command is pending, route the first reply/card to the panel
    const pending = pendingCmdRef.current;
    if (pending && (msg.type === 'reply' || msg.type === 'card' || msg.type === 'buttons')) {
      pendingCmdRef.current = null;
      if (msg.type === 'card') {
        const card = msg as Extract<BridgeIncoming, { type: 'card' }>;
        setCmdResult({ command: pending, content: '', format: 'card', card: card.card });
      } else if (msg.type === 'buttons') {
        const btns = msg as Extract<BridgeIncoming, { type: 'buttons' }>;
        setCmdResult({ command: pending, content: btns.content, format: 'buttons', buttons: btns.buttons });
      } else {
        const reply = msg as Extract<BridgeIncoming, { type: 'reply' }>;
        setCmdResult({ command: pending, content: reply.content, format: 'markdown' });
      }
      setTyping(false);
      return;
    }

    if (msg.type === 'reply') {
      setMessages(prev => {
        const streamIdx = prev.findIndex(m => m.streaming && m.role === 'assistant');
        if (streamIdx >= 0) {
          const updated = [...prev];
          updated[streamIdx] = { ...updated[streamIdx], content: msg.content, format: (msg as any).format === 'markdown' ? 'markdown' : 'text', streaming: false };
          return updated;
        }
        return [...prev, { id: `reply-${Date.now()}`, role: 'assistant', content: msg.content, format: (msg as any).format === 'markdown' ? 'markdown' : 'text' }];
      });
      setTyping(false);
    } else if (msg.type === 'reply_stream') {
      const stream = msg as Extract<BridgeIncoming, { type: 'reply_stream' }>;
      if (stream.done) {
        setMessages(prev => {
          const idx = prev.findIndex(m => m.streaming);
          if (idx >= 0) {
            const updated = [...prev];
            updated[idx] = { ...updated[idx], content: stream.full_text, streaming: false };
            return updated;
          }
          return [...prev, { id: `stream-done-${Date.now()}`, role: 'assistant', content: stream.full_text, format: 'markdown' }];
        });
        setTyping(false);
      } else {
        setMessages(prev => {
          const idx = prev.findIndex(m => m.streaming);
          if (idx >= 0) {
            const updated = [...prev];
            updated[idx] = { ...updated[idx], content: stream.full_text };
            return updated;
          }
          return [...prev, { id: `stream-${Date.now()}`, role: 'assistant', content: stream.full_text, format: 'markdown', streaming: true }];
        });
      }
    } else if (msg.type === 'card') {
      const card = msg as Extract<BridgeIncoming, { type: 'card' }>;
      setMessages(prev => [...prev, { id: `card-${Date.now()}`, role: 'assistant', content: '', format: 'card', card: card.card }]);
      setTyping(false);
    } else if (msg.type === 'buttons') {
      const btns = msg as Extract<BridgeIncoming, { type: 'buttons' }>;
      setMessages(prev => [...prev, { id: `btn-${Date.now()}`, role: 'assistant', content: btns.content, format: 'buttons', buttons: btns.buttons }]);
      setTyping(false);
    } else if (msg.type === 'typing_start') {
      setTyping(true);
      setTurnStarted(true);
    } else if (msg.type === 'typing_stop') {
      setTyping(false);
      setTurnStarted(false);
    } else if (msg.type === 'preview_start') {
      const ps = msg as Extract<BridgeIncoming, { type: 'preview_start' }>;
      const handle = `web-preview-${++previewHandleCounter.current}`;
      sendPreviewAck(ps.ref_id, handle);
      setMessages(prev => [...prev, { id: `stream-${handle}`, role: 'assistant', content: ps.content, format: 'markdown', streaming: true }]);
    } else if (msg.type === 'update_message') {
      const um = msg as Extract<BridgeIncoming, { type: 'update_message' }>;
      setMessages(prev => {
        const idx = prev.findIndex(m => m.streaming);
        if (idx >= 0) {
          const updated = [...prev];
          updated[idx] = { ...updated[idx], content: um.content };
          return updated;
        }
        return prev;
      });
    } else if (msg.type === 'delete_message') {
      setMessages(prev => {
        const idx = prev.findIndex(m => m.streaming);
        if (idx >= 0) return prev.filter((_, i) => i !== idx);
        return prev;
      });
    }
  }, []);

  const { status: bridgeStatus, sendMessage: bridgeSend, sendCardAction, sendPreviewAck } = useBridgeSocket({
    bridgeCfg,
    sessionKey,
    projectName: projectName || '',
    onMessage: handleBridgeMessage,
  });

  useEffect(() => {
    setTyping(false);
    setTurnStarted(false);
    if (!projectName || !sessionKey || bridgeStatus !== 'connected') return;
    let active = true;
    let timer: ReturnType<typeof setTimeout>;
    const refresh = async () => {
      try {
        const detail = await getProject(projectName, sessionKey);
        if (active) setProjectStatus({ key: sessionKey, detail });
      } catch {
        // Preserve the last confirmed state during transient network failures.
      } finally {
        if (active) timer = setTimeout(refresh, 2500);
      }
    };
    void refresh();
    return () => { active = false; clearTimeout(timer); };
  }, [bridgeStatus, projectName, sessionKey]);

  // Scroll to bottom on new messages
  useEffect(() => {
    messagesEnd.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages, typing]);

  const selectedThreadID = externalSession?.thread.id;
  useEffect(() => {
    if (!projectName || !selectedThreadID) return;
    let active = true;
    let timer: ReturnType<typeof setTimeout>;
    const refresh = async () => {
      try {
        if (mobile && document.hidden) return;
        const latest = await readExternalSession(projectName, selectedThreadID, mobile);
        if (active && latest.id === selectedThreadID) {
          setExternalBusy(latest.busy);
          if (mobile) setExternalActivity(latest.activity ?? []);
          setExternalSession(previous => previous?.thread.id === latest.id &&
            (previous.thread.name !== latest.name || previous.thread.cwd !== latest.cwd)
            ? { ...previous, thread: { ...previous.thread, name: latest.name, cwd: latest.cwd } } : previous);
        }
      } catch {
        // The existing connection indicator reports loss of the bridge.
      } finally {
        if (active) timer = setTimeout(refresh, mobile ? 3000 : 5000);
      }
    };
    timer = setTimeout(refresh, mobile ? 0 : 5000);
    return () => { active = false; clearTimeout(timer); };
  }, [mobile, projectName, selectedThreadID]);

  const isConnected = bridgeStatus === 'connected';
  const detail = isConnected && projectStatus?.key === sessionKey ? projectStatus.detail : undefined;
  const historyOnly = Boolean(userPickedSession && currentSession && (
    !currentSession.active || (detail?.active_session_id && detail.active_session_id !== currentSession.id)
  ));
  const canSend = isConnected && !historyOnly && !loading && (!externalMode || Boolean(externalSession));
  const isRunning = turnStarted || detail?.session_busy === true || (externalMode && externalBusy);
  const activeDirectory = externalMode ? externalSession?.thread.cwd : currentSession?.desktop_project || detail?.work_dir || (mobile ? initialDirectory : undefined);
  const sessionTitle = (externalSession?.thread.name !== externalSession?.thread.id && externalSession?.thread.name) || currentSession?.name || t('chat.defaultSession');
  const mobileStatus = historyOnly ? t('chat.historyOnly') : isRunning ? t('chat.turnRunning')
    : externalSession || detail?.session_busy === false ? t('chat.turnIdle') : t('chat.turnUnknown');

  const stopCurrentTurn = async () => {
    if (projectName && selectedThreadID && !turnStarted && detail?.session_busy !== true) {
      try {
        await interruptExternalSession(projectName, selectedThreadID);
        setExternalBusy(false);
      } catch (failure) {
        setActionError(failure instanceof Error ? failure.message : t('chat.sessionActionFailed'));
      }
      return;
    }
    bridgeSend('/stop');
  };

  // Send message
  const handleSend = useCallback(() => {
    if (!input.trim() || !canSend) return;
    const content = input.trim();
    if (externalMode && /^\/clear$/i.test(content)) {
      setInput('');
      return;
    }
    if (externalMode && /^\/(new|switch|cancel|reset)(\s|$)/i.test(content)) {
      setDrawerOpen(true);
      return;
    }
    setInput('');
    setSending(true);

    const cmdToken = content.split(/\s/, 1)[0];
    const isKnownCmd = knownCommands.has(cmdToken);
    if (isKnownCmd && !chatCommands.has(cmdToken)) {
      pendingCmdRef.current = cmdToken;
    } else {
      setMessages(prev => [...prev, { id: `user-${Date.now()}`, role: 'user', content }]);
    }
    bridgeSend(content);
    setTimeout(() => setSending(false), 300);
  }, [input, canSend, bridgeSend, externalMode]);

  const handleKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing || e.keyCode === 229) return;
    if (!mobile && e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      handleSend();
    }
    if (e.key === '/' && !input) {
      e.preventDefault();
      setCmdOpen(true);
    }
  };

  // Commands whose result should go to the message stream (they change state)
  const chatCommands = new Set(['/new', '/stop', '/switch', '/delete-mode', '/upgrade']);
  const knownCommands = new Set(slashCommands.map(c => c.cmd));

  const handleCmdSelect = useCallback((cmd: SlashCommand) => {
    setCmdOpen(false);
    if (!canSend) return;
    if (externalMode && (cmd.cmd === '/new' || cmd.cmd === '/switch')) { setDrawerOpen(true); return; }

    if (chatCommands.has(cmd.cmd)) {
      setMessages(prev => [...prev, { id: `user-${Date.now()}`, role: 'user', content: cmd.cmd }]);
    } else {
      pendingCmdRef.current = cmd.cmd;
    }
    bridgeSend(cmd.cmd);
  }, [canSend, bridgeSend, externalMode]);

  const handleCardAction = useCallback((value: string) => {
    if (!canSend) return;
    // If the command panel is showing, route the follow-up response back to it
    if (cmdPanelRef.current) {
      pendingCmdRef.current = cmdPanelRef.current;
    }
    sendCardAction(value);
  }, [canSend, sendCardAction]);


  const handleNewSession = useCallback(async () => {
    if (!projectName || !isConnected || loading || creatingSession) return;
    setCreatingSession(true);
    setActionError('');
    try {
      const bytes = crypto.getRandomValues(new Uint8Array(16));
      const suffix = Array.from(bytes, value => value.toString(16).padStart(2, '0')).join('');
      const newKey = `${webSessionKey}:${suffix}`;
      await createSession(projectName, { session_key: newKey });
      const { sessions: updated } = await listSessions(projectName);
      const created = updated.find(session => session.active && session.session_key === newKey);
      if (!created) throw new Error(t('chat.sessionActionFailed'));
      setSessions(updated);
      await switchToSession(created);
    } catch {
      setActionError(t('chat.sessionActionFailed'));
    } finally {
      setCreatingSession(false);
    }
  }, [projectName, isConnected, loading, creatingSession, webSessionKey, switchToSession, t]);

  const openSessionDrawer = () => {
    setDrawerOpen(true);
    setActionError('');
    if (!projectName || externalMode) return;
    listSessions(projectName)
      .then(({ sessions: updated, partial }) => {setSessions(updated); setPartialHistory(Boolean(partial));})
      .catch(() => setActionError(t('chat.sessionActionFailed')));
  };

  const openChatCommand = (command: string) => {
    const action = slashCommands.find(entry => entry.cmd === command);
    if (action) handleCmdSelect(action);
  };

  if (applicationDisabled) {
    return (
      <div className="space-y-3 py-8 text-center text-sm text-gray-700 dark:text-gray-200">
        <p>{t('appRuntime.unavailable')}</p>
        <Link to="/chat" className="text-accent underline">{t('nav.chat')}</Link>
      </div>
    );
  }

  if (loading && !drawerOpen && !currentSession && sessions.length === 0) {
    return <div className="flex items-center justify-center h-64 text-gray-400 animate-pulse">Loading...</div>;
  }

  return (
    <div className={cn('flex min-w-0 flex-col animate-fade-in', mobile ? 'min-h-0 flex-1' : 'h-[calc(100dvh-8rem)]')}>
      {mobile ? <MobileChatToolbar
        app={projectName}
        project={externalProjectName || projectName || t('nav.projects')}
        directory={activeDirectory}
        title={sessionTitle}
        connection={<StatusBadge status={bridgeStatus} />}
        status={<span role="status" className={cn('shrink-0 rounded-full px-2 py-1 text-xs', isConnected && isRunning ? 'bg-blue-50 text-blue-700 dark:bg-blue-950 dark:text-blue-300' : 'bg-gray-100 text-gray-600 dark:bg-gray-800 dark:text-gray-300')}>{mobileStatus}</span>}
        onSwitch={openSessionDrawer}
      /> : <header className="shrink-0 space-y-3 border-b border-gray-200 pb-3 dark:border-gray-800">
        <div className="flex items-start gap-2">
          <Link to="/chat" aria-label={t('nav.chat')} className="mt-0.5 rounded-lg p-2 text-gray-500 hover:bg-gray-100 dark:hover:bg-gray-800">
            <ArrowLeft size={17} />
          </Link>
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <h2 className="truncate text-lg font-semibold text-gray-900 dark:text-white">{projectName}</h2>
              <StatusBadge status={bridgeStatus} />
            </div>
            {activeDirectory && (
              <div className="mt-1 flex min-w-0 items-center gap-1.5 text-xs text-gray-500 dark:text-gray-400" title={activeDirectory}>
                <FolderOpen size={13} className="shrink-0" />
                <span className="truncate">{activeDirectory}</span>
              </div>
            )}
          </div>
          <span role="status" className={cn('shrink-0 rounded-full px-2.5 py-1 text-xs font-medium', canSend && isRunning
            ? 'bg-blue-50 text-blue-700 dark:bg-blue-950 dark:text-blue-300'
            : 'bg-gray-100 text-gray-600 dark:bg-gray-800 dark:text-gray-300')}>
            {mobileStatus}
          </span>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          {!externalMode && <Button variant="primary" size="sm" onClick={handleNewSession} disabled={!isConnected || loading || creatingSession}>
            {creatingSession ? <Loader2 size={14} className="animate-spin" /> : <Plus size={14} />} {t('cmd.new')}
          </Button>}
          <Button variant={externalMode ? 'primary' : 'secondary'} size="sm" onClick={openSessionDrawer}>
            <List size={14} /> {t(externalMode ? 'chat.switchThreads' : 'chat.sessions')}
          </Button>
          <Button variant="secondary" size="sm" onClick={() => void stopCurrentTurn()} disabled={!canSend || !isRunning}>
            <Square size={13} /> {t('chat.stopTurn')}
          </Button>
          {!externalMode && <Button variant="ghost" size="sm" onClick={() => openChatCommand('/model')} disabled={!canSend || isRunning} aria-label={t('cmd.model')} title={t('cmd.model')}>
            <Brain size={14} /> {detail?.current_model || t('cmd.model')}
          </Button>}
          {!externalMode && <Button variant="ghost" size="sm" onClick={() => openChatCommand('/mode')} disabled={!canSend || isRunning} aria-label={t('cmd.mode')} title={t('cmd.mode')}>
            <Shield size={14} /> {detail?.agent_mode ? t(`chat.modes.${detail.agent_mode}`, { defaultValue: detail.agent_mode }) : t('cmd.mode')}
          </Button>}
        </div>
        {(externalSession || currentSession) && <p className="truncate text-xs text-gray-500 dark:text-gray-400">{sessionTitle}</p>}
        {actionError && <p role="alert" className="text-xs text-red-600 dark:text-red-400">{actionError}</p>}
      </header>}
      {mobile && actionError && <p role="alert" className="shrink-0 py-1 text-xs text-red-600 dark:text-red-400">{actionError}</p>}

      {/* Messages */}
      <div className={cn('min-h-0 flex-1 overflow-y-auto space-y-5', mobile ? 'py-3' : 'py-6')}>
        {messages.length === 0 && !loading && (
          <div className="flex flex-col items-center justify-center h-full text-center py-12">
            <div className="w-16 h-16 rounded-2xl bg-accent/10 flex items-center justify-center mb-4">
              <Bot size={32} className="text-accent" />
            </div>
            <p className="text-sm text-gray-500 dark:text-gray-400 mb-1">{t('chat.emptyHint')}</p>
          </div>
        )}
        {messages.map((msg) => {
          const isUser = msg.role === 'user';
          const isEmpty = !msg.content && !msg.card && !msg.buttons && !msg.imageUrl && !msg.fileName;
          return (
            <div key={msg.id} className={cn('flex gap-3', isUser ? 'justify-end' : 'justify-start')}>
              {!isUser && (
                <div className="w-8 h-8 rounded-lg bg-accent/10 flex items-center justify-center shrink-0 mt-1">
                  <Bot size={16} className="text-accent" />
                </div>
              )}
              <div className={cn(
                'group/msg relative rounded-2xl px-5 py-3.5 text-sm',
                isUser
                  ? 'max-w-[70%] bg-accent text-black rounded-br-md'
                  : 'max-w-[85%] bg-white dark:bg-gray-800/80 border border-gray-200 dark:border-gray-700/60 text-gray-900 dark:text-gray-100 rounded-bl-md shadow-sm',
                msg.streaming && 'animate-pulse-subtle',
              )}>
                {isEmpty ? (
                  <p className="text-xs text-gray-400 dark:text-gray-500 italic">{t('chat.unsupportedMessage', '[Unsupported message]')}</p>
                ) : msg.format === 'card' ? (
                  <CardBlock card={msg.card} onAction={handleCardAction} />
                ) : msg.format === 'buttons' && msg.buttons ? (
                  <ButtonsBlock content={msg.content} buttons={msg.buttons} onAction={handleCardAction} />
                ) : msg.format === 'image' && msg.imageUrl ? (
                  <ImageBlock url={msg.imageUrl} />
                ) : msg.format === 'file' && msg.fileName ? (
                  <FileBlock name={msg.fileName} size={msg.fileSize} />
                ) : isUser ? (
                  <div className="whitespace-pre-wrap">{msg.content}</div>
                ) : (
                  <RenderMarkdown content={msg.content} />
                )}
                {msg.streaming && (
                  <span className="inline-block w-1.5 h-4 bg-accent/60 rounded-sm ml-0.5 animate-pulse" />
                )}
                {!isUser && !msg.streaming && msg.content && (
                  <MsgCopyButton text={msg.content} />
                )}
              </div>
              {isUser && (
                <div className="w-8 h-8 rounded-lg bg-gray-200 dark:bg-gray-700 flex items-center justify-center shrink-0 mt-1">
                  <User size={16} className="text-gray-500" />
                </div>
              )}
            </div>
          );
        })}
        {typing && !messages.some(m => m.streaming) && (
          <div className="flex gap-3 justify-start">
            <div className="w-8 h-8 rounded-lg bg-accent/10 flex items-center justify-center shrink-0 mt-1">
              <Bot size={16} className="text-accent" />
            </div>
            <div className="rounded-2xl px-5 py-3.5 text-sm bg-white dark:bg-gray-800/80 border border-gray-200 dark:border-gray-700/60 rounded-bl-md shadow-sm">
              <div className="flex gap-1.5">
                <span className="w-2 h-2 bg-gray-400 rounded-full animate-bounce" style={{ animationDelay: '0ms' }} />
                <span className="w-2 h-2 bg-gray-400 rounded-full animate-bounce" style={{ animationDelay: '150ms' }} />
                <span className="w-2 h-2 bg-gray-400 rounded-full animate-bounce" style={{ animationDelay: '300ms' }} />
              </div>
            </div>
          </div>
        )}
        <div ref={messagesEnd} />
      </div>

      {mobile && externalSession && <MobileActivity key={selectedThreadID} turns={externalActivity} busy={isRunning} />}

      {/* Input area */}
      <div className={cn('border-t border-gray-200 dark:border-gray-800 shrink-0', mobile ? 'pt-2' : 'pt-3')}>
        {canSend ? (
          <>
          {mobile && <div className="mb-1.5 flex min-w-0 items-center gap-2">
            {externalMode && projectName && selectedThreadID ? (
              <SharedModelPicker key={selectedThreadID} project={projectName} thread={selectedThreadID} />
            ) : <Button variant="ghost" size="sm" onClick={() => openChatCommand('/model')} disabled={isRunning}>
              <Brain size={14} /> {detail?.current_model || t('cmd.model')}
            </Button>}
            {isRunning && <Button variant="secondary" size="sm" className="ml-auto shrink-0" onClick={() => void stopCurrentTurn()}>
              <Square size={13} /> {t('chat.stopTurn', { defaultValue: 'Stop' })}
            </Button>}
          </div>}
          <div className="relative flex items-end gap-2">
            {/* Command palette trigger */}
            <div className="relative">
              <button
                ref={cmdBtnRef}
                type="button"
                onClick={() => setCmdOpen(!cmdOpen)}
                className={cn(
                  'p-3 rounded-xl transition-all duration-200',
                  cmdOpen
                    ? 'bg-accent/15 text-accent ring-1 ring-accent/30'
                    : 'text-gray-400 hover:text-gray-600 dark:hover:text-gray-200 hover:bg-gray-100 dark:hover:bg-white/[0.06]',
                )}
                title={t('chat.commands')}
              >
                <Slash size={18} />
              </button>
              <CommandPalette
                open={cmdOpen}
                onClose={() => setCmdOpen(false)}
                onSelect={handleCmdSelect}
                anchorRef={cmdBtnRef}
              />
            </div>

            {/* Text input */}
            <div className="flex-1 relative">
              <textarea
                rows={mobile ? 2 : 1}
                enterKeyHint={mobile ? 'enter' : 'send'}
                value={input}
                onChange={(e) => setInput(e.target.value)}
                onKeyDown={handleKeyDown}
                placeholder={t('chat.inputPlaceholder')}
                className={cn('block w-full resize-y px-4 py-3 pr-11 rounded-xl border border-gray-300 dark:border-gray-700 bg-white dark:bg-gray-800 text-gray-900 dark:text-white focus:outline-none focus:ring-2 focus:ring-accent/50 focus:border-accent transition-colors placeholder:text-gray-400', mobile ? 'text-base' : 'text-sm')}
                disabled={sending}
              />
              {input && (
                <button type="button" aria-label={t('chat.clearInput', { defaultValue: 'Clear input' })}
                  title={t('chat.clearInput', { defaultValue: 'Clear input' })} onClick={() => setInput('')}
                  className="absolute right-1 top-1 rounded-lg p-2 text-gray-500 hover:text-accent">
                  <X size={16} />
                </button>
              )}
            </div>

            {/* Send button */}
            <button
              type="button"
              onClick={handleSend}
              disabled={sending || !input.trim()}
              className="p-3 rounded-xl bg-accent text-black hover:bg-accent-dim transition-colors disabled:opacity-50 flex items-center"
            >
              {sending ? <Loader2 size={18} className="animate-spin" /> : <Send size={18} />}
            </button>
          </div>
          </>
        ) : externalMode && !externalSession ? (
          <button type="button" onClick={openSessionDrawer} className="w-full py-3 text-center text-sm text-gray-500">{t('chat.selectThreadHint')}</button>
        ) : historyOnly ? (
          <div className="flex flex-wrap justify-between gap-2 items-center px-2 py-3 text-sm text-gray-500 dark:text-gray-400">
            <span className="min-w-0 truncate" title={currentSession?.desktop_project}>{currentSession?.desktop_project
              ? t(currentSession.prompts_only ? 'chat.promptsOnly' : 'chat.historyOnly')+' · '+currentSession.desktop_project : t('chat.historyOnlyHint')}</span>
            {currentSession?.can_resume && <Button size="sm" disabled={!isConnected || loading} onClick={()=>void switchToSession(currentSession,true)}>{t('chat.resumeDesktop')}</Button>}
          </div>
        ) : !bridgeCfg ? (
          <div className="flex items-center gap-2 px-4 py-3 text-sm text-amber-600 dark:text-amber-400 bg-amber-50 dark:bg-amber-900/20 rounded-xl">
            <WifiOff size={14} />
            <span>{bridgeAvailability.unavailable === 'management-error'
              ? t('sessions.managementUnavailable')
              : bridgeAvailability.unavailable === 'start-failed'
                ? t('sessions.bridgeStartFailed', { detail: bridgeAvailability.detail ? `: ${bridgeAvailability.detail}` : '' })
                : t('sessions.bridgeNotAvailable')}</span>
          </div>
        ) : bridgeStatus === 'disconnected' || bridgeStatus === 'error' ? (
          <div className="flex items-center gap-2 px-4 py-3 text-sm text-amber-600 dark:text-amber-400 bg-amber-50 dark:bg-amber-900/20 rounded-xl">
            <WifiOff size={14} />
            <span>{t('sessions.bridgeDisconnected')}</span>
          </div>
        ) : (
          <div className="flex items-center gap-2 px-4 py-3 text-sm text-gray-400 bg-gray-50 dark:bg-gray-800/50 rounded-xl">
            <Loader2 size={14} className="animate-spin" />
            <span>{t('sessions.bridgeConnecting')}</span>
          </div>
        )}
      </div>

      {/* Session drawer */}
      {externalMode && drawerOpen && projectName && (
        <ExternalSessionPicker project={projectName} selected={selectedThreadID} onSelect={selectExternalSession} onCreateSession={showExternalSession} onClose={() => setDrawerOpen(false)} />
      )}
      {!externalMode && <SessionDrawer
        partial={partialHistory}
        open={drawerOpen}
        onClose={() => setDrawerOpen(false)}
        sessions={sessions}
        currentSessionId={currentSession?.id || ''}
        onSelect={switchToSession}
        onNewSession={handleNewSession}
      />}

      {/* Command result panel */}
      <CommandResultPanel
        result={cmdResult}
        onClose={() => setCmdResult(null)}
        onCardAction={handleCardAction}
      />
    </div>
  );
}
