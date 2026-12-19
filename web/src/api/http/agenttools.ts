import { agentToolsGet, agentToolsPut } from '../generated'
import type { AgentTool } from '../areaTypes'
import { ok } from './core'

export interface AgentToolsApi {
  getAgentTools(): Promise<AgentTool[]>
  putAgentTools(enabled: string[]): Promise<AgentTool[]>
}

export const agentToolsApi: AgentToolsApi = {
  async getAgentTools() {
    return (await agentToolsGet(ok)).data.tools
  },
  async putAgentTools(enabled) {
    return (await agentToolsPut({ ...ok, body: { enabled } })).data.tools
  },
}
