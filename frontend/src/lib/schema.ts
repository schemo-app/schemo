import type { Schema, SchemaField } from '../../bindings/schemo/internal/domain'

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

/** The path that holds a field: `data[].attributes` holds `data[].attributes.name`, and `data`
 *  holds `data[].attributes`, because a list and the field that carries it are one row. */
function parentOf(name: string): string {
  const at = name.lastIndexOf('.')
  if (at < 0) return ''
  const path = name.slice(0, at)
  return path.endsWith('[]') ? path.slice(0, -2) : path
}

/** The fields of an answer worth listing beside its example: those that say what the example
 *  cannot (a description, the values allowed, that a value may be null or is going away) with the
 *  fields that hold them, so a nested name keeps its place. Names and types alone are the example
 *  told twice, so an answer whose fields say nothing more lists none. The cloud page lists the same. */
export function telling(fields: SchemaField[]): SchemaField[] {
  const says = (field: SchemaField) => !!field.description?.trim() || !!field.schema?.enum?.length ||
    !!field.schema?.nullable || !!field.schema?.deprecated
  const kept = new Set<string>()
  for (const field of fields) {
    if (!says(field)) continue
    for (let name = field.name; name && !kept.has(name); name = parentOf(name)) kept.add(name)
  }
  return fields.filter((field) => kept.has(field.name))
}
