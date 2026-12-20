export type TenantService = 'rag' | 'skills' | 'sdd' | 'messages'

const storageKey = (service: TenantService) => `any-agents.tenant.${service}`
const listeners = new Set<(service: TenantService) => void>()

export function getTenant(service: TenantService): string {
  try {
    return localStorage.getItem(storageKey(service)) ?? ''
  } catch {
    return ''
  }
}

export function setTenant(service: TenantService, tenant: string): void {
  try {
    if (tenant) localStorage.setItem(storageKey(service), tenant)
    else localStorage.removeItem(storageKey(service))
  } catch {
    return
  }
  listeners.forEach((l) => l(service))
}

export function subscribeTenant(listener: (service: TenantService) => void): () => void {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export const GLOBAL_PROJECT = 'global'

const SERVICES: TenantService[] = ['rag', 'skills', 'sdd', 'messages']
const PROJECT_KEY = 'any-agents.project'
const projectListeners = new Set<() => void>()

export const DEFAULT_PROJECT = 'default'

export function getProject(): string {
  try {
    return localStorage.getItem(PROJECT_KEY) || DEFAULT_PROJECT
  } catch {
    return DEFAULT_PROJECT
  }
}

export function setProject(project: string): void {
  try {
    if (project) localStorage.setItem(PROJECT_KEY, project)
    else localStorage.removeItem(PROJECT_KEY)
  } catch {
    return
  }
  for (const service of SERVICES) setTenant(service, project === GLOBAL_PROJECT ? '' : project)
  projectListeners.forEach((l) => l())
}

export function subscribeProject(listener: () => void): () => void {
  projectListeners.add(listener)
  return () => projectListeners.delete(listener)
}

export function projectScope(): { project_id?: string } {
  const project = getProject()
  return project ? { project_id: project } : {}
}
