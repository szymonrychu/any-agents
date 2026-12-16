import type { FieldError, JsonSchema } from '../types'

export interface SchemaResult {
  errors: FieldError[]
  /** paths the schema does not know (the API server would prune them) */
  unknown: string[]
}

/**
 * Small validator for the structural OpenAPI v3 schema of a CRD.
 * Checks types, enums, bounds, patterns, required and lists unknown fields.
 * CEL rules (x-kubernetes-validations) are not evaluated; the real server does that.
 */
export function checkAgainstSchema(schema: JsonSchema, value: unknown, path = ''): SchemaResult {
  const out: SchemaResult = { errors: [], unknown: [] }
  walk(schema, value, path, out)
  return out
}

function err(out: SchemaResult, path: string, message: string) {
  out.errors.push({ path, message })
}

function join(path: string, key: string | number): string {
  if (typeof key === 'number') return `${path}[${key}]`
  return path ? `${path}.${key}` : key
}

function walk(schema: JsonSchema, value: unknown, path: string, out: SchemaResult) {
  if (value === null || value === undefined) {
    if (schema.nullable !== true) err(out, path, 'must not be empty')
    return
  }
  const intOrString = schema['x-kubernetes-int-or-string'] === true
  if (intOrString) {
    if (typeof value !== 'number' && typeof value !== 'string') err(out, path, 'must be a number or a string')
    return
  }
  if (schema.enum && !schema.enum.includes(value)) {
    err(out, path, `must be one of: ${schema.enum.join(', ')}`)
    return
  }
  switch (schema.type) {
    case 'string':
      if (typeof value !== 'string') return err(out, path, 'must be text')
      if (schema.minLength !== undefined && value.length < schema.minLength) err(out, path, `must be at least ${schema.minLength} characters`)
      if (schema.maxLength !== undefined && value.length > schema.maxLength) err(out, path, `must be at most ${schema.maxLength} characters`)
      if (schema.pattern && !toRegExp(schema.pattern).test(value)) err(out, path, `must match ${schema.pattern}`)
      return
    case 'integer':
    case 'number':
      if (typeof value !== 'number') return err(out, path, 'must be a number')
      if (schema.type === 'integer' && !Number.isInteger(value)) return err(out, path, 'must be a whole number')
      if (schema.minimum !== undefined && value < schema.minimum) err(out, path, `must be at least ${schema.minimum}`)
      if (schema.maximum !== undefined && value > schema.maximum) err(out, path, `must be at most ${schema.maximum}`)
      return
    case 'boolean':
      if (typeof value !== 'boolean') err(out, path, 'must be true or false')
      return
    case 'array': {
      if (!Array.isArray(value)) return err(out, path, 'must be a list')
      if (schema.minItems !== undefined && value.length < schema.minItems) err(out, path, `needs at least ${schema.minItems} items`)
      if (schema.maxItems !== undefined && value.length > schema.maxItems) err(out, path, `allows at most ${schema.maxItems} items`)
      if (schema.items) value.forEach((v, i) => walk(schema.items as JsonSchema, v, join(path, i), out))
      return
    }
    case 'object':
    case undefined: {
      if (typeof value !== 'object' || Array.isArray(value)) return err(out, path, 'must be an object')
      const obj = value as Record<string, unknown>
      const props = schema.properties
      const preserve = schema['x-kubernetes-preserve-unknown-fields'] === true
      for (const req of schema.required ?? []) {
        if (obj[req] === undefined) err(out, join(path, req), 'is required')
      }
      for (const [k, v] of Object.entries(obj)) {
        const sub = props?.[k]
        if (sub) walk(sub, v, join(path, k), out)
        else if (schema.additionalProperties && typeof schema.additionalProperties === 'object') walk(schema.additionalProperties, v, join(path, k), out)
        else if (schema.additionalProperties === true || preserve || !props) continue
        else out.unknown.push(join(path, k))
      }
    }
  }
}

/** CRD patterns are RE2 and may use POSIX classes. */
function toRegExp(pattern: string): RegExp {
  const posix = pattern
    .replace(/\[:space:\]/g, '\\s')
    .replace(/\[:alnum:\]/g, 'a-zA-Z0-9')
    .replace(/\[:alpha:\]/g, 'a-zA-Z')
    .replace(/\[:digit:\]/g, '0-9')
  return new RegExp(posix)
}
