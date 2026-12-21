import { readFileSync } from 'node:fs'
import { afterEach, beforeAll, expect, it, vi } from 'vitest'
import { client } from '../generated/client.gen'
import { projectsApi } from './projects'

type Schema = { properties: Record<string, unknown>; required?: string[] }
const spec = JSON.parse(readFileSync('../api/openapi.json', 'utf8')) as {
  paths: Record<string, Record<string, { requestBody?: { content: { 'application/json': { schema: Schema } } } }>>
}
const schemaOf = (path: string, method: string) => spec.paths[path]![method]!.requestBody?.content['application/json'].schema

beforeAll(() => client.setConfig({ baseUrl: 'http://localhost' }))
afterEach(() => vi.unstubAllGlobals())

it('sends bodies the op schemas accept', async () => {
  const calls: { method: string; path: string; body: Record<string, unknown> }[] = []
  vi.stubGlobal('fetch', vi.fn(async (req: Request) => {
    const text = await req.text()
    calls.push({ method: req.method.toLowerCase(), path: new URL(req.url).pathname.replace(/\/projects\/.+$/, '/projects/{id}'), body: text ? JSON.parse(text) : {} })
    return new Response('{}', { status: 200, headers: { 'Content-Type': 'application/json' } })
  }))
  const input = { id: 'p1', title: 'P', github: ['o/r'], gitlab: [], agents: ['ns/a'] }
  await projectsApi.createProject(input)
  await projectsApi.updateProject(input)
  await projectsApi.deleteProject('p1')
  expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual(['post /api/v1/projects', 'put /api/v1/projects/{id}', 'delete /api/v1/projects/{id}'])
  for (const c of calls) {
    const schema = schemaOf(c.path, c.method)
    if (!schema) continue
    expect(Object.keys(c.body).filter((k) => !(k in schema.properties)), `${c.method} ${c.path}`).toEqual([])
    expect((schema.required ?? []).filter((k) => !(k in c.body)), `${c.method} ${c.path}`).toEqual([])
  }
})
