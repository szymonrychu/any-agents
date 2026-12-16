import { describe, expect, it } from 'vitest'
import { checkAgainstSchema } from '../schemaCheck'
import { CRD_SCHEMAS } from '../schemas'
import { CONFIG_SEEDS, computeUsedBy, seedToObject } from './config'

describe('config fixtures against their CRD schemas', () => {
  const all = Object.entries(CONFIG_SEEDS).flatMap(([kind, seeds]) => seeds.map((s) => seedToObject(kind, s)))

  it('has about three objects for each of the six kinds', () => {
    expect(Object.keys(CONFIG_SEEDS)).toHaveLength(6)
    for (const seeds of Object.values(CONFIG_SEEDS)) expect(seeds).toHaveLength(3)
  })

  it.each(all.map((o) => [`${o.kind}/${o.name}`, o] as const))('%s is valid', (_n, o) => {
    const schema = CRD_SCHEMAS[o.kind]!
    const spec = checkAgainstSchema(schema.spec, o.object.spec, 'spec')
    expect(spec.errors).toEqual([])
    if (o.object.status) {
      const status = checkAgainstSchema(schema.status!, o.object.status, 'status')
      expect(status.errors).toEqual([])
      expect(status.unknown).toEqual([])
    }
    const expectedUnknown = o.name === 'claude-fable-5-2' ? ['spec.fallbackModel'] : []
    expect(spec.unknown).toEqual(expectedUnknown)
  })

  it('mixes managers and has one object that is not ready', () => {
    const sources = new Set(all.map((o) => o.managedBy.source))
    expect(sources).toEqual(new Set(['git', 'helm', 'console', 'unknown']))
    expect(all.filter((o) => o.readiness === 'not_ready').length).toBeGreaterThanOrEqual(1)
    for (const o of all) expect(o.managedBy.writable).toBe(o.managedBy.source === 'unknown' || o.managedBy.source === 'console')
  })

  it('keeps comments in the yaml text and never a secret value', () => {
    expect(all.some((o) => o.yaml.includes('# '))).toBe(true)
    for (const o of all) expect(o.yaml).not.toMatch(/(sk-|ghp_|glpat-|eyJ)/)
  })

  it('computes used-by from the specs', () => {
    const used = computeUsedBy(all)
    expect(used.get('Harness/claude-code')?.map((u) => u.name)).toContain('implementor')
    expect(used.get('AgentTemplate/coder')?.map((u) => u.name)).toContain('implementor')
  })
})
