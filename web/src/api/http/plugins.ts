import { pluginAdd, pluginDelete, pluginGet, pluginList, pluginScan, pluginUsage } from '../generated'
import type * as Wire from '../generated/types.gen'
import type { Plugin, PluginScan, PluginSource, PluginUsage, UsedBy } from '../types'
import { allPages, ok } from './core'

export interface PluginsApi {
  listPlugins(): Promise<Plugin[]>
  getPlugin(id: string): Promise<Plugin>
  scanPlugin(source: PluginSource): Promise<PluginScan>
  addPlugin(source: PluginSource): Promise<Plugin>
  deletePlugin(id: string): Promise<void>
  getPluginUsage(id: string): Promise<PluginUsage>
}

type WirePlugin = Wire.PluginGetResponse

const scanOf = (p: Wire.PluginScanResponse): PluginScan => ({
  name: p.name,
  description: p.description,
  repo: p.repo,
  ref: p.ref,
  commit: p.commit,
  path: p.path,
  skills: p.skills,
})

export const toPlugin = (p: WirePlugin): Plugin => ({ ...scanOf(p), id: p.id, addedBy: p.added_by, addedAt: p.added_at })

const usedBy = (r: Wire.ObjectRef): UsedBy => ({ kind: r.kind, name: r.name, ...(r.namespace ? { namespace: r.namespace } : {}) })

export const pluginsApi: PluginsApi = {
  listPlugins: () => allPages(async (cursor) => (await pluginList({ ...ok, query: { limit: 200, ...(cursor ? { cursor } : {}) } })).data).then((l) => l.map(toPlugin)),
  async getPlugin(id) {
    return toPlugin((await pluginGet({ ...ok, path: { id } })).data)
  },
  async scanPlugin(source) {
    return scanOf((await pluginScan({ ...ok, body: source })).data)
  },
  async addPlugin(source) {
    return toPlugin((await pluginAdd({ ...ok, body: source })).data)
  },
  async deletePlugin(id) {
    await pluginDelete({ ...ok, path: { id } })
  },
  async getPluginUsage(id) {
    const { data } = await pluginUsage({ ...ok, path: { id } })
    return { templates: data.templates.map(usedBy), agents: data.agents.map(usedBy) }
  },
}
