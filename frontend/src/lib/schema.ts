import type { Schema } from '../../bindings/schemo/internal/domain'

// What an API description declares about a value, in the words a reader scans: the type with its
// format, then the bounds and the values it may take. The page in the cloud says the same things.

/** The type as written beside a name: `integer[]`, `string (date-time)`, `string | integer`. */
export function typeLabel(schema: Schema | null | undefined): string {
  if (!schema?.type) return ''
  const kind = schema.type === 'array' && schema.items ? `${schema.items}[]` : schema.type
  return schema.format ? `${kind} (${schema.format})` : kind
}

export interface SchemaWords {
  values: string
  byDefault: string
  atLeast: string
  atMost: string
  range: string
  length: string
  items: string
}

/** The bounds a value is held to, `from…to` where both are written and one side otherwise. */
function bound(min: number | null | undefined, max: number | null | undefined, words: SchemaWords): string {
  const has = (value: number | null | undefined): value is number => typeof value === 'number'
  if (has(min) && has(max)) return words.range.replace('{min}', String(min)).replace('{max}', String(max))
  if (has(min)) return words.atLeast.replace('{n}', String(min))
  if (has(max)) return words.atMost.replace('{n}', String(max))
  return ''
}

/** The lines that say what values are allowed: the listed values, the default and each bound. */
export function constraints(schema: Schema | null | undefined, words: SchemaWords): string[] {
  if (!schema) return []
  const out: string[] = []
  if (schema.enum?.length) out.push(`${words.values}: ${schema.enum.join(', ')}`)
  if (schema.default) out.push(`${words.byDefault}: ${schema.default}`)
  const value = bound(schema.minimum, schema.maximum, words)
  if (value) out.push(value)
  const length = bound(schema.minLength, schema.maxLength, words)
  if (length) out.push(`${words.length}: ${length}`)
  const items = bound(schema.minItems, schema.maxItems, words)
  if (items) out.push(`${words.items}: ${items}`)
  return out
}

/** Whether a request carries anything a description declared, so the section is worth showing. */
export function declares(node: {
  params?: { schema?: Schema | null }[] | null
  pathParams?: { schema?: Schema | null }[] | null
  bodyFields?: unknown[] | null
  responses?: { description?: string; fields?: unknown[] | null }[] | null
  deprecated?: boolean
}): boolean {
  return !!node.deprecated ||
    [...(node.params ?? []), ...(node.pathParams ?? [])].some((row) => !!row.schema) ||
    !!node.bodyFields?.length ||
    !!node.responses?.some((one) => !!one.description || !!one.fields?.length)
}
