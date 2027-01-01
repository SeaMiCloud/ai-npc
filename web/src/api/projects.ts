import api from './client';

export interface ProjectSummary {
  name: string;
  application_enabled?: boolean;
  agent_type: string;
  platforms: string[];
  sessions_count: number;
  heartbeat_enabled: boolean;
  external_sessions?: boolean;
}

export interface PlatformConfigInfo {
  type: string;
  allow_from?: string;
}

export interface ProjectDetail {
  desktop_history?: boolean;
  name: string;
  application_enabled?: boolean;
  agent_type: string;
  work_dir?: string;
  agent_mode?: string;
  current_model?: string;
  desktop_application?: boolean;
  cli_application?: boolean;
  active_session_id?: string;
  external_sessions?: boolean;
  session_busy?: boolean;
  show_context_indicator?: boolean;
  show_workdir_indicator?: boolean;
  reply_footer?: boolean;
  inject_sender?: boolean;
  provider_refs?: string[];
  platform_configs?: PlatformConfigInfo[];
  platforms: { type: string; connected: boolean }[];
  sessions_count: number;
  active_session_keys: string[];
  workspace_mode?: string;
  workspace_base_dir?: string;
  heartbeat: {
    enabled: boolean;
    paused: boolean;
    interval_mins: number;
    session_key: string;
  };
  settings: {
    admin_from: string;
    language: string;
    disabled_commands: string[];
  };
}

export interface ProjectSettingsUpdate {
  language?: string;
  admin_from?: string;
  disabled_commands?: string[];
  work_dir?: string;
  mode?: string;
  agent_type?: string;
  show_context_indicator?: boolean;
  show_workdir_indicator?: boolean;
  reply_footer?: boolean;
  inject_sender?: boolean;
  platform_allow_from?: Record<string, string>;
  workspace_mode?: string;
  workspace_base_dir?: string;
}

export interface WorkspaceBinding {
  channel_key: string;
  channel_name: string;
  workspace: string;
  bound_at: string;
  active?: boolean;
  last_activity?: string;
}

export const listAgentTypes = () => api.get<{ agents: string[]; platforms: string[] }>('/agents');

export const listProjects = (includeDisabled = false, light = false) =>
  api.get<{ projects: ProjectSummary[] }>('/projects', includeDisabled ? { include_disabled: '1' } : light ? {light:'1'} : undefined);
export const setApplicationEnabled = (name: string, enabled: boolean) =>
  api.put<{ enabled: boolean }>(`/projects/${encodeURIComponent(name)}/application-enabled`, { enabled });
export const getProject = (name: string, sessionKey?: string, light = false) =>
  api.get<ProjectDetail>(`/projects/${encodeURIComponent(name)}`, sessionKey ? { session_key: sessionKey } : light ? {light:'1'} : undefined);
export const updateProject = (name: string, body: ProjectSettingsUpdate) => api.patch(`/projects/${name}`, body);

export const addPlatformToProject = (projectName: string, body: {
  type: string; options: Record<string, any>; work_dir?: string; agent_type?: string;
}) => api.post<{ message: string; restart_required: boolean }>(`/projects/${projectName}/add-platform`, body);

export const deleteProject = (name: string) =>
  api.delete<{ message: string; restart_required: boolean }>(`/projects/${name}`);

export const listWorkspaces = (name: string) =>
  api.get<{ base_dir: string; bindings: WorkspaceBinding[]; suggestions?: string[] }>(`/projects/${name}/workspaces`);

export const bindWorkspace = (name: string, body: { channel_key: string; channel_name?: string; workspace: string }) =>
  api.post<{ message: string; workspace: string }>(`/projects/${name}/workspaces`, body);

export const unbindWorkspace = (name: string, channelKey: string) =>
  api.delete(`/projects/${name}/workspaces/${encodeURIComponent(channelKey)}`);


export interface ApplicationStatus {
  installed: boolean;
  checked?: boolean;
  cli_version?: string;
  executable?: string;
  connected: boolean;
  desktop_running: boolean;
  desktop_connected: boolean;
  endpoint: string;
  saved_endpoint: string;
  active_endpoint: string;
  restart_required: boolean;
  auto_start: boolean;
}

export const getApplication = (name: string) =>
  api.get<ApplicationStatus>(`/projects/${encodeURIComponent(name)}/application`);
export const runApplication = (name: string, action: 'check' | 'start' | 'save', endpoint: string, autoStart?: boolean) =>
  api.post<ApplicationStatus>(`/projects/${encodeURIComponent(name)}/application`, { action, endpoint, auto_start: autoStart });
