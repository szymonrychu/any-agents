import { ApiError } from '../types'
import type {
  RepoImport,
  RepoImportInput,
  RepoScan,
  RepoScanInput,
  SkillCategory,
  SkillDetail,
  SkillProvenance,
  SkillSummary,
  SkillsFilter,
  SkillVersion,
} from '../types'

export interface SkillsApi {
  listSkillCategories(): Promise<SkillCategory[]>
  listSkills(filter?: SkillsFilter): Promise<SkillSummary[]>
  getSkill(name: string): Promise<SkillDetail>
  listSkillVersions(name: string): Promise<SkillVersion[]>
  scanSkillRepo(input: RepoScanInput): Promise<RepoScan>
  importSkills(input: RepoImportInput): Promise<RepoImport>
}

const BASE = '/api/skills/v1'

const CODES: Record<number, ApiError['code']> = {
  400: 'validation',
  401: 'unauthenticated',
  403: 'forbidden',
  404: 'not_found',
  409: 'conflict',
  502: 'unavailable',
}

async function call<T>(path: string, init?: RequestInit): Promise<T> {
  let res: Response
  try {
    res = await fetch(BASE + path, { credentials: 'same-origin', ...init })
  } catch {
    throw new ApiError({ code: 'offline', message: 'No connection to the server.', retryable: true })
  }
  if (res.ok) return (await res.json()) as T
  let message = 'The skills service could not do that.'
  try {
    const body = (await res.json()) as { error?: string }
    if (body.error) message = body.error
  } catch {
    // not JSON: a proxy page
  }
  throw new ApiError({ code: CODES[res.status] ?? 'internal', message, status: res.status, retryable: res.status === 502 })
}

const post = <T>(path: string, body: unknown) =>
  call<T>(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })

interface WireSource {
  repo: string
  path: string
  version: string
  sha: string
  modified: boolean
  url: string
}

interface WireSummary {
  name: string
  description: string
  category: string
  version: number
  manual_only: boolean
  source?: WireSource | null
}

const sourceOf = (s?: WireSource | null): SkillProvenance | null =>
  s ? { repo: s.repo, path: s.path, version: s.version, sha: s.sha, modified: s.modified, url: s.url } : null

const summaryOf = (s: WireSummary): SkillSummary => ({
  name: s.name,
  description: s.description,
  category: s.category,
  version: s.version,
  manualOnly: s.manual_only,
  source: sourceOf(s.source),
})

export const mountable = (s: SkillSummary): boolean => !!(s.source?.repo && s.source.sha && s.source.path)

export interface SkillEntry {
  name: string
  source: { git: { url: string; commit: string }; path: string }
}

export function skillEntry(s: SkillSummary): SkillEntry | null {
  const src = s.source
  if (!src || !mountable(s)) return null
  return { name: s.name, source: { git: { url: `https://github.com/${src.repo}`, commit: src.sha }, path: src.path } }
}

export const sameEntry = (a: unknown, b: SkillEntry): boolean => {
  const e = a as Partial<SkillEntry> | null
  return e?.name === b.name && e.source?.git?.url === b.source.git.url && e.source.git.commit === b.source.git.commit && e.source.path === b.source.path
}

export const skillsApi: SkillsApi = {
  listSkillCategories: () => call<SkillCategory[]>('/categories'),
  async listSkills(filter = {}) {
    const q = new URLSearchParams()
    if (filter.q) {
      q.set('q', filter.q)
      q.set('limit', '50')
    } else if (filter.category) q.set('category', filter.category)
    const qs = q.toString()
    return (await call<WireSummary[]>(`/skills${qs ? `?${qs}` : ''}`)).map(summaryOf)
  },
  async getSkill(name) {
    const d = await call<WireSummary & { markdown: string; files: { path: string; size: number }[] }>(`/skills/${encodeURIComponent(name)}`)
    return { ...summaryOf(d), markdown: d.markdown, files: d.files.map((f) => ({ path: f.path, size: f.size })) }
  },
  async listSkillVersions(name) {
    const v = await call<{ version: number; note: string; by: string; at: string; source?: WireSource | null }[]>(`/skills/${encodeURIComponent(name)}/versions`)
    return v.map((x) => ({ version: x.version, note: x.note, by: x.by, at: x.at, source: sourceOf(x.source) }))
  },
  scanSkillRepo: (input) => post<RepoScan>('/repos/scan', input),
  importSkills: (input) => post<RepoImport>('/repos/import', { ...input, publish: true }),
}
