// Callouts are quotes marked the way GitHub marks them: the first line of the quote is only
// `[!NOTE]`, `[!TIP]`, `[!IMPORTANT]`, `[!WARNING]` or `[!CAUTION]`, in any case. In a tool that does
// not know them the block stays an ordinary quote, so a description written this way never breaks.

export const CALLOUT_KINDS = ['note', 'tip', 'important', 'warning', 'caution'] as const
export type CalloutKind = (typeof CALLOUT_KINDS)[number]

/** The marker alone on the quote's first line, with the line break that ends it. */
export const CALLOUT_MARKER = /^\[!(note|tip|important|warning|caution)\][ \t]*(?:\n|$)/i

// Lucide's info, lightbulb, message-square-exclamation-point, triangle- and octagon-exclamation-point,
// drawn inline because the description is HTML the window draws from a string, not components.
const ICONS: Record<CalloutKind, string> = {
  note: '<circle cx="12" cy="12" r="10"/><path d="M12 16v-4"/><path d="M12 8h.01"/>',
  tip: '<path d="M15 14c.2-1 .7-1.7 1.5-2.5 1-.9 1.5-2.2 1.5-3.5A6 6 0 0 0 6 8c0 1 .2 2.2 1.5 3.5.7.7 1.3 1.5 1.5 2.5"/><path d="M9 18h6"/><path d="M10 22h4"/>',
  important: '<path d="M22 17a2 2 0 0 1-2 2H6.828a2 2 0 0 0-1.414.586l-2.202 2.202A.71.71 0 0 1 2 21.286V5a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2z"/><path d="M12 15h.01"/><path d="M12 7v4"/>',
  warning: '<path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"/><path d="M12 9v4"/><path d="M12 17h.01"/>',
  caution: '<path d="M15.312 2a2 2 0 0 1 1.414.586l4.688 4.688A2 2 0 0 1 22 8.688v6.624a2 2 0 0 1-.586 1.414l-4.688 4.688a2 2 0 0 1-1.414.586H8.688a2 2 0 0 1-1.414-.586l-4.688-4.688A2 2 0 0 1 2 15.312V8.688a2 2 0 0 1 .586-1.414l4.688-4.688A2 2 0 0 1 8.688 2z"/><path d="M12 16h.01"/><path d="M12 8v4"/>',
}

/** The icon of a kind; hidden from assistive technology, since the title beside it says the same. */
export function calloutIcon(kind: CalloutKind): string {
  return `<svg class="callout-icon" viewBox="0 0 24 24" aria-hidden="true">${ICONS[kind]}</svg>`
}

/** The kind a marker names, or nothing. */
export function calloutKind(marker: string): CalloutKind | undefined {
  const found = CALLOUT_MARKER.exec(marker)
  return found ? (found[1].toLowerCase() as CalloutKind) : undefined
}

// The parts of mdast-util-to-markdown's text handler a serializer override needs; Milkdown does not
// export those types, and its handler is called with exactly these.
interface TextState {
  stack: string[]
  indexStack: number[]
  safe(value: string, config: object): string
}

/**
 * keepCalloutMarker serialises text for the visual editor the way the default handler does, except
 * the marker at the start of a quote: remark escapes every `[` it writes, and `\[!WARNING]` is no
 * longer a marker, so switching visual ↔ Markdown would turn a callout back into a quote.
 */
export function keepCalloutMarker(node: { value: string }, _parent: unknown, state: TextState, info: object): string {
  const written = state.safe(node.value, info)
  const { stack, indexStack } = state
  const depth = stack.length
  const opensQuote =
    stack[depth - 1] === 'phrasing' &&
    stack[depth - 2] === 'paragraph' &&
    stack[depth - 3] === 'blockquote' &&
    // The text is the paragraph's first, and the paragraph is the quote's first.
    indexStack[indexStack.length - 1] === 0 &&
    indexStack[indexStack.length - 2] === 0
  if (!opensQuote || !CALLOUT_MARKER.test(node.value)) return written
  // Only the escape of the marker's own bracket is taken back; the rest is written as remark wrote it.
  return written.replace(/^\\\[/, '[')
}
