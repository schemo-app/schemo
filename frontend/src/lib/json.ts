import { jsonLanguage } from '@codemirror/lang-json'
import { parseExactJson } from './jsonNumber'
import { highlightTree, tagHighlighter, tags } from '@lezer/highlight'

/** Result of attempting to parse a JSON string. */
export interface ParsedJson {
  ok: boolean
  value: unknown
  error?: string
}

/** Safely parses a string into JSON, returning a result object with error details on failure. */
export function tryParseJson(text: string): ParsedJson {
  if (text == null || text.trim() === '') {
    return { ok: false, value: null, error: 'empty body' }
  }
  try {
    return { ok: true, value: JSON.parse(text) }
  } catch (e) {
    return { ok: false, value: null, error: e instanceof Error ? e.message : String(e) }
  }
}

/** Whether text typed as JSON fails to parse. */
export function isBrokenJson(text: string): boolean {
  return !!text.trim() && !text.includes('{{') && !tryParseJson(text).ok
}

/** Formats a JS value as an indented JSON string, falling back to string conversion on failure.
 *  The unit is the editor's own answer where an editor asked; the views get two spaces. */
export function prettyJson(value: unknown, unit: string | number = 2): string {
  try {
    return JSON.stringify(value, null, unit) ?? ''
  } catch {
    return String(value)
  }
}

/** Indents a JSON text like `prettyJson`, its numbers written as they were sent. Null when the text
 *  is not JSON. */
export function prettyJsonText(text: string, unit: string | number = 2): string | null {
  const { ok, value } = parseExactJson(text)
  return ok ? prettyJson(value, unit) : null
}

// `\\.` swallows other escapes whole, so the `u` of an escaped backslash is never read as one.
const escape = /\\(?:u([0-9a-f]{4})|.)/gi

/** Shows non-ASCII `\uXXXX` escapes as the characters they stand for; the text stays the same JSON.
 *  Line separators stay escaped: the viewer would break the line at them. */
export function unescapeJsonUnicode(text: string): string {
  return text.replace(escape, (match, hex?: string) => {
    const code = hex ? parseInt(hex, 16) : 0
    return code >= 0xa0 && code !== 0x2028 && code !== 0x2029 ? String.fromCharCode(code) : match
  })
}

/** A stretch of a text and the class of the token it is, empty for a stretch that is none. */
export interface JsonPart {
  text: string
  tone: string
}

const tones = tagHighlighter([
  { tag: [tags.string, tags.propertyName], class: 'tok-str' },
  { tag: tags.number, class: 'tok-num' },
  { tag: tags.bool, class: 'tok-bool' },
  { tag: tags.null, class: 'tok-null' },
])

/** Cuts a text into the stretches the JSON grammar colours and the ones between them. */
export function jsonParts(text: string): JsonPart[] {
  const parts: JsonPart[] = []
  let at = 0
  highlightTree(jsonLanguage.parser.parse(text), tones, (from, to, tone) => {
    if (from > at) parts.push({ text: text.slice(at, from), tone: '' })
    parts.push({ text: text.slice(from, to), tone })
    at = to
  })
  if (at < text.length) parts.push({ text: text.slice(at), tone: '' })
  return parts
}
