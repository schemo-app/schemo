import type { ParsedJson } from './json'

// Parse with source access and raw output are in the engine but not yet in TypeScript's lib.
type SourceReviver = (key: string, value: unknown, context?: { source?: string }) => unknown
const native = JSON as unknown as {
  parse(text: string, reviver: SourceReviver): unknown
  rawJSON?(text: string): unknown
}

/** A number written in a way JavaScript would not write it back: an integer past 2^53 would be
 *  rounded, and `1.10` would lose its zero. It reads, sorts and serializes as it was sent. */
export class JsonNumber {
  constructor(readonly source: string) {}

  toString(): string {
    return this.source
  }

  valueOf(): number {
    return Number(this.source)
  }

  toJSON(): unknown {
    return native.rawJSON?.(this.source) ?? this.valueOf()
  }
}

export function isJsonNumber(value: unknown): value is number | JsonNumber {
  return typeof value === 'number' || value instanceof JsonNumber
}

/** Parses JSON with every number kept as the text wrote it. */
export function parseExactJson(text: string): ParsedJson {
  try {
    const value = native.parse(text, (_key, value, context) =>
      typeof value === 'number' && context?.source && String(value) !== context.source
        ? new JsonNumber(context.source)
        : value
    )
    return { ok: true, value }
  } catch (e) {
    return { ok: false, value: null, error: e instanceof Error ? e.message : String(e) }
  }
}
