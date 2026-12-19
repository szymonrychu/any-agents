import { ApiError } from '../types'
import { getTenant, type TenantService } from './tenants'

const CODES: Record<number, ApiError['code']> = {
  400: 'validation',
  401: 'unauthenticated',
  403: 'forbidden',
  404: 'not_found',
  409: 'conflict',
  502: 'unavailable',
}

export function upstreamCall(base: string, service: TenantService, tenantHeader: string) {
  async function request(path: string, init?: RequestInit): Promise<Response> {
    let res: Response
    try {
      const headers = new Headers(init?.headers)
      const tenant = getTenant(service)
      if (tenant) headers.set(tenantHeader, tenant)
      res = await fetch(base + path, { credentials: 'same-origin', ...init, headers })
    } catch {
      throw new ApiError({ code: 'offline', message: 'No connection to the server.', retryable: true })
    }
    if (res.ok) return res
    let message = `The ${service} service could not do that.`
    try {
      const body = (await res.json()) as { error?: string }
      if (body.error) message = body.error
    } catch {
      // not JSON: a proxy page
    }
    throw new ApiError({ code: CODES[res.status] ?? 'internal', message, status: res.status, retryable: res.status === 502 })
  }
  async function call<T>(path: string, init?: RequestInit): Promise<T> {
    const res = await request(path, init)
    const text = res.status === 204 ? '' : await res.text()
    return (text ? JSON.parse(text) : undefined) as T
  }
  async function text(path: string): Promise<string> {
    return (await request(path)).text()
  }
  type Raw = { raw: Blob | string; type: string }
  async function send<T>(method: string, path: string, body?: unknown): Promise<T> {
    if (body === undefined) return call<T>(path, { method })
    if (body instanceof FormData) return call<T>(path, { method, body })
    if (typeof body === 'object' && body !== null && 'raw' in body && 'type' in body) {
      const { raw, type } = body as Raw
      return call<T>(path, { method, headers: { 'Content-Type': type }, body: raw })
    }
    return call<T>(path, { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })
  }
  return {
    call,
    text,
    send,
    post: <T>(path: string, body?: unknown) => send<T>('POST', path, body),
    patch: <T>(path: string, body?: unknown) => send<T>('PATCH', path, body),
    put: <T>(path: string, body?: unknown) => send<T>('PUT', path, body),
    del: <T>(path: string) => send<T>('DELETE', path),
    form: <T>(path: string, body: FormData, method = 'POST') => send<T>(method, path, body),
  }
}
