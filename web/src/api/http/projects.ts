import { agentList, projectList, sessionList } from '../generated'
import type { GlobalOverview, ProjectOption } from '../types'
import { allPages, ok } from './core'
import { toAgentOption } from './sessions'
import { GLOBAL_PROJECT } from './tenants'

export interface ProjectsApi {
  listProjects(): Promise<ProjectOption[]>
  getGlobalOverview(): Promise<GlobalOverview>
}

export const projectsApi: ProjectsApi = {
  listProjects: () => allPages((cursor) => projectList({ ...ok, query: { cursor, limit: 200 } }).then((r) => r.data)).then((l) => l.map((p) => ({ id: p.id, title: p.title }))),

  async getGlobalOverview() {
    const agents = await allPages((cursor) => agentList({ ...ok, query: { cursor, limit: 200, project_id: GLOBAL_PROJECT } }).then((r) => r.data))
    const pages = await Promise.all(agents.map((a) => sessionList({ ...ok, query: { agent: `${a.namespace}/${a.name}`, root_only: true, limit: 50 } }).then((r) => r.data.items)))
    return { agents: agents.map(toAgentOption), sessions: pages.flat().map((s) => ({ id: s.id, agent: s.agent.name, state: s.state, projectId: s.project_id ?? GLOBAL_PROJECT })) }
  },
}
