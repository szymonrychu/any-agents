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
