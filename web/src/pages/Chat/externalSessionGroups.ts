import type { ExternalProject, ExternalSession } from '@/api/sessions';

export interface ProjectGroup {
  id: string;
  projectID?: string;
  name: string;
  path: string;
  sessions: ExternalSession[];
}

function normalizePath(path: string): string {
  const normalized = path.replace(/\\/g, '/').replace(/\/+$/, '');
  return /^[a-z]:/i.test(normalized) || normalized.startsWith('//') ? normalized.toLowerCase() : normalized;
}

export function groupExternalSessions(projects: ExternalProject[], sessions: ExternalSession[], query: string): ProjectGroup[] {
  const groups = new Map<string, ProjectGroup>();
  for (const project of projects) {
    groups.set(project.id, { id: project.id, projectID: project.id, name: project.name, path: project.roots[0] ?? '', sessions: [] });
  }
  const roots = projects.flatMap(project => project.roots.filter(Boolean).map(path => ({
    id: project.id, path: normalizePath(path),
  }))).sort((a, b) => b.path.length - a.path.length);
  const distinct = new Map(sessions.map(session => [session.id, session]));
  for (const session of distinct.values()) {
    const directory = normalizePath(session.cwd);
    const matchingRoot = roots.find(root => directory === root.path || directory.startsWith(root.path + '/'));
    const id = session.project_id && groups.has(session.project_id) ? session.project_id
      : matchingRoot?.id ?? 'path:' + directory;
    if (!groups.has(id)) {
      groups.set(id, { id, name: session.cwd.replace(/\\/g, '/').replace(/\/+$/, '').split('/').pop() || session.cwd,
        path: session.cwd, sessions: [] });
    }
    groups.get(id)!.sessions.push(session);
  }
  const needle = query.trim().toLocaleLowerCase();
  return [...groups.values()].flatMap(group => {
    group.sessions.sort((a,b) => Number(!!b.busy) - Number(!!a.busy) || (b.updated_at || 0) - (a.updated_at || 0));
    if (!needle || (group.name + ' ' + group.path).toLocaleLowerCase().includes(needle)) return [group];
    const matching = group.sessions.filter(session => (session.name + ' ' + session.cwd).toLocaleLowerCase().includes(needle));
    return matching.length ? [{ ...group, sessions: matching }] : [];
  });
}
