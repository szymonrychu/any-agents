import { agentList, projectCreate, projectDelete, projectList, projectUpdate, sessionList } from '../generated'
import type { GlobalOverview, ProjectDetail, ProjectInput, ProjectOption } from '../types'
import { allPages, ok, type EventMappers } from './core'
import { toAgentOption } from './sessions'
import { GLOBAL_PROJECT } from './tenants'

export interface ProjectsApi {
  listProjects(): Promise<ProjectOption[]>
  listProjectDetails(): Promise<ProjectDetail[]>
  createProject(input: ProjectInput): Promise<void>
  updateProject(input: ProjectInput): Promise<void>
  deleteProject(id: string): Promise<void>
  getGlobalOverview(): Promise<GlobalOverview>
}

const listAll = () => allPages((cursor) => projectList({ ...ok, query: { cursor, limit: 200 } }).then((r) => r.data))
const content = (i: ProjectInput) => ({ title: i.title, repositories: { github: i.github, gitlab: i.gitlab } })

export const projectsApi: ProjectsApi = {
  listProjects: () => listAll().then((l) => l.map((p) => ({ id: p.id, title: p.title }))),

  listProjectDetails: () =>
    listAll().then((l) =>
      l.map((p) => ({
        id: p.id,
        title: p.title,
        managedBy: p.managed_by === 'console' ? 'console' : 'helm',
        shadowed: p.shadowed ?? false,
        github: p.repositories.github ?? [],
        gitlab: p.repositories.gitlab ?? [],
        agents: (p.agents ?? []).map((a) => ({ name: a.name, pinned: a.pinned ?? false })),
      })),
    ),

  async createProject(i) {
    await projectCreate({ ...ok, body: { id: i.id, ...content(i) } })
    if (i.agents.length > 0) await projectUpdate({ ...ok, path: { id: i.id }, body: { ...content(i), agents: i.agents } })
  },
  async updateProject(i) {
    await projectUpdate({ ...ok, path: { id: i.id }, body: { ...content(i), agents: i.agents } })
  },
  async deleteProject(id) {
    await projectDelete({ ...ok, path: { id } })
  },

  async getGlobalOverview() {
    const agents = await allPages((cursor) => agentList({ ...ok, query: { cursor, limit: 200, project_id: GLOBAL_PROJECT } }).then((r) => r.data))
    const pages = await Promise.all(agents.map((a) => sessionList({ ...ok, query: { agent: `${a.namespace}/${a.name}`, root_only: true, limit: 50 } }).then((r) => r.data.items)))
    return { agents: agents.map(toAgentOption), sessions: pages.flat().map((s) => ({ id: s.id, agent: s.agent.name, state: s.state, projectId: s.project_id ?? GLOBAL_PROJECT })) }
  },
}

export const projectsEvents: EventMappers = {
  'project.created': () => [{ type: 'invalidate', key: ['projects'] }],
  'project.updated': () => [{ type: 'invalidate', key: ['projects'] }],
  'project.deleted': () => [{ type: 'invalidate', key: ['projects'] }],
}
