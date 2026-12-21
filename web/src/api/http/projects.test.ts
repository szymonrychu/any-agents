import { afterEach, beforeAll, expect, it, vi } from 'vitest'
import { client } from '../generated/client.gen'
import { projectsApi } from './projects'

beforeAll(() => client.setConfig({ baseUrl: 'http://localhost' }))
afterEach(() => vi.unstubAllGlobals())

it('creates a project without agents and assigns them with an update', async () => {
  const calls: { method: string; path: string; body: Record<string, unknown> }[] = []
  vi.stubGlobal('fetch', vi.fn(async (req: Request) => {
    calls.push({ method: req.method, path: new URL(req.url).pathname, body: await req.json() })
    return new Response('{}', { status: 200, headers: { 'Content-Type': 'application/json' } })
  }))
  await projectsApi.createProject({ id: 'p1', title: 'P', github: ['o/r'], gitlab: [], agents: ['ns/a'] })
  expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual(['POST /api/v1/projects', 'PUT /api/v1/projects/p1'])
  expect(calls[0]!.body).not.toHaveProperty('agents')
  expect(calls[1]!.body).toMatchObject({ agents: ['ns/a'] })
})

it('creates a project with one call when no agent is picked', async () => {
  const fetchMock = vi.fn(async () => new Response('{}', { status: 200, headers: { 'Content-Type': 'application/json' } }))
  vi.stubGlobal('fetch', fetchMock)
  await projectsApi.createProject({ id: 'p2', title: 'P', github: [], gitlab: [], agents: [] })
  expect(fetchMock).toHaveBeenCalledTimes(1)
})
