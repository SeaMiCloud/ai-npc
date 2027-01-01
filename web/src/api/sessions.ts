import api from './client';

export interface LastMessage {
  role: string;
  content: string;
  timestamp: string;
}

export interface Session {
  desktop_project?: string;
  desktop_source?: string;
  status_unknown?: boolean;
  can_resume?: boolean;
  prompts_only?: boolean;
  id: string;
  session_key: string;
  name: string;
  platform: string;
  agent_type: string;
  active: boolean;
  live: boolean;
  busy?: boolean;
  created_at: string;
  updated_at: string;
  history_count: number;
  last_message: LastMessage | null;
	user_id?: string;
  user_name?: string;
	chat_id?: string;
  chat_name?: string;
	chat_type?: string;
  agent_session_id?: string;
}

export interface SessionDetail extends Session {
  agent_session_id: string;
  history: { role: string; content: string; timestamp: string }[];
}

export const listSessions = (project: string) =>
  api.get<{ sessions: Session[]; partial?: boolean; active_keys: Record<string, string> }>(`/projects/${encodeURIComponent(project)}/sessions`);
export const resumeDesktopSession = (project: string, id: string) =>
  api.post<SessionDetail>(`/projects/${encodeURIComponent(project)}/sessions/${encodeURIComponent(id)}/resume`);
export const getSession = (project: string, id: string, historyLimit?: number) =>
  api.get<SessionDetail>(`/projects/${project}/sessions/${id}`, historyLimit ? { history_limit: String(historyLimit) } : undefined);
export const createSession = (project: string, body: { session_key: string; name?: string }) =>
  api.post(`/projects/${project}/sessions`, body);
export const deleteSession = (project: string, id: string) => api.delete(`/projects/${project}/sessions/${id}`);
export const switchSession = (project: string, body: { session_key: string; session_id: string }) =>
  api.post(`/projects/${project}/sessions/switch`, body);
export const sendMessage = (project: string, body: { session_key: string; message: string }) =>
  api.post(`/projects/${project}/send`, body);

export interface ExternalProject {
  id: string;
  name: string;
  roots: string[];
}

export interface ExternalSession {
  id: string;
  project_id?: string;
  updated_at?: number;
  name: string;
  cwd: string;
  busy: boolean;
  status_unknown?: boolean;
  history?: SessionDetail['history'];
  activity?: ExternalTurnActivity[];
}

export interface ExternalTurnActivity {
  id: string;
  status: 'inProgress' | 'completed' | 'failed' | 'interrupted' | 'unknown';
  headline?: string;
  commands: number;
  running_commands: number;
  files: number;
  searches: number;
  tools: number;
}

export interface ExternalModelChoice { model: string; effort: string }

export interface ExternalModelOptions {
  models: { model: string; name: string; default_effort?: string; efforts: string[] }[];
  choice: ExternalModelChoice;
}

export interface ExternalSessionBinding {
  session_id: string;
  session_key: string;
  thread: ExternalSession;
}

const externalSessionsPath = (project: string) => `/projects/${encodeURIComponent(project)}/external-sessions`;
export interface RecentSession {
  desktop_project?: string;
  status_unknown?: boolean;
  id: string;
  project: string;
  name: string;
  updated_at: string;
  busy: boolean;
  active: boolean;
  live: boolean;
  last_message?: { content: string };
}

export const listRecentSessions = (cursor?: string, limit = 6) =>
  api.get<{ sessions: RecentSession[]; next_cursor?: string; partial?: boolean; refreshing?: boolean }>(
    '/recent-sessions', cursor ? { cursor } : {limit:String(limit)},
  );
export const listExternalSessions = (project: string, cursor?: string) =>
  api.get<{ sessions: ExternalSession[]; projects?: ExternalProject[]; next_cursor?: string; refreshing?:boolean; partial?:boolean }>(externalSessionsPath(project), cursor ? { cursor } : {index:'1'});

export async function* externalPages(project: string, cursor?: string) {
  const seen = new Set<string>();
  do {
    if (cursor) seen.add(cursor);
    const page = await listExternalSessions(project, cursor);
    yield page;
    cursor = page.next_cursor;
  } while (cursor && !seen.has(cursor));
}
export const createExternalProject = (application: string, cwd: string, name: string) =>
  api.post<ExternalProject>(`/projects/${encodeURIComponent(application)}/external-projects`, { cwd, name });
export const createExternalSession = (application: string, workspace: { project_id: string } | { cwd: string }) =>
  api.post<ExternalSessionBinding>(externalSessionsPath(application), workspace);
export const bindExternalSession = (project: string, id: string) =>
  api.post<ExternalSessionBinding>(`${externalSessionsPath(project)}/${encodeURIComponent(id)}`);
export const readExternalSession = (project: string, id: string, activity = false) =>
  api.get<ExternalSession>(`${externalSessionsPath(project)}/${encodeURIComponent(id)}`, activity ? { activity: '1' } : undefined);
export const getExternalModelOptions = (project: string, id: string) =>
  api.get<ExternalModelOptions>(`${externalSessionsPath(project)}/${encodeURIComponent(id)}/models`);
export const setExternalModel = (project: string, id: string, choice: ExternalModelChoice) =>
  api.put<ExternalModelChoice>(`${externalSessionsPath(project)}/${encodeURIComponent(id)}/models`, choice);
export const interruptExternalSession = (project: string, id: string) =>
  api.post(`${externalSessionsPath(project)}/${encodeURIComponent(id)}/interrupt`);
