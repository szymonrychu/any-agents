import { ApiError } from '../types'

const CODES: Record<number, ApiError['code']> = {
  400: 'validation',
  401: 'unauthenticated',
  403: 'forbidden',
  404: 'not_found',
  409: 'conflict',
  502: 'unavailable',
}

export function upstreamCall(base: string, service: string) {
  async function call<T>(path: string, init?: RequestInit): Promise<T> {
    let res: Response
    try {
      res = await fetch(base + path, { credentials: 'same-origin', ...init })
    } catch {
      throw new ApiError({ code: 'offline', message: 'No connection to the server.', retryable: true })
    }
    if (res.ok) return (await res.json()) as T
    let message = `The ${service} service could not do that.`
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
  return { call, post }
}
