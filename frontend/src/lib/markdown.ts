import DOMPurify from 'dompurify'
import { Marked, marked, type Tokens } from 'marked'
import { t } from '../i18n'
import { calloutIcon, calloutKind, type CalloutKind } from './callouts'

// marked cannot turn raw HTML off, so this allow-list does, holding exactly what GFM writes.
const ALLOWED_TAGS = [
  'p',
  'br',
  'hr',
  'h1',
  'h2',
  'h3',
  'h4',
  'h5',
  'h6',
  'ul',
  'ol',
  'li',
  'blockquote',
  'pre',
  'code',
  'strong',
  'em',
  'del',
  'a',
  'table',
  'thead',
  'tbody',
  'tr',
  'th',
  'td',
  // A callout and its icon; the icon's shapes are the only SVG a description draws.
  'div',
  'svg',
  'path',
  'circle',
]
// `img` is left out on purpose: a picture in a description is a request to a stranger. `class` is
// what marked puts `language-x` on a fence with, and what names a callout's kind; `align` is its
// table alignment; the rest draw a callout's icon.
const ALLOWED_ATTR = ['href', 'title', 'start', 'align', 'class', 'viewBox', 'd', 'cx', 'cy', 'r', 'aria-hidden']

type Callout = Tokens.Blockquote & { callout?: CalloutKind }

const descriptions = new Marked({
  gfm: true,
  breaks: false,
  // The marker is taken off the quote's first line before it is drawn, so the rest of the quote is
  // drawn as any quote's text is.
  walkTokens(token) {
    if (token.type !== 'blockquote') return
    const quote = token as Callout
    const first = quote.tokens[0]
    if (first?.type !== 'paragraph') return
    const lead = first.tokens?.[0]
    if (lead?.type !== 'text') return
    const kind = calloutKind(lead.text)
    if (!kind) return
    quote.callout = kind
    const marker = /^[^\n]*(?:\n|$)/.exec(lead.text)![0]
    lead.text = lead.text.slice(marker.length)
    lead.raw = lead.raw.slice(marker.length)
    if (!lead.text) first.tokens!.shift()
    // A marker with nothing under it on its own lines leaves no paragraph to draw.
    if (!first.tokens!.length) quote.tokens.shift()
  },
  renderer: {
    blockquote(token) {
      const kind = (token as Callout).callout
      if (!kind) return false
      const title = escapeHtml(t(`callouts.${kind}`))
      return `<div class="callout callout-${kind}">\n<p class="callout-title">${calloutIcon(kind)}${title}</p>\n${this.parser.parse(token.tokens)}</div>\n`
    },
  },
})

function escapeHtml(text: string): string {
  return text.replace(/[&<>"']/g, (char) => `&#${char.charCodeAt(0)};`)
}

/** renderMarkdown turns a description into the HTML the window draws for it. */
export function renderMarkdown(text: string): string {
  const html = descriptions.parse(text, { async: false })
  return DOMPurify.sanitize(html, {
    ALLOWED_TAGS,
    ALLOWED_ATTR,
    ALLOW_DATA_ATTR: false,
  })
}

/** The headings of a description down to a level, with the marks of their text taken off. */
/** A heading of a Markdown document, as a table of contents lists it. */
export interface MarkdownHeading {
  level: number
  label: string
}

export function markdownHeadings(text: string, deepest = 3): MarkdownHeading[] {
  return marked.lexer(text).flatMap((token) =>
    token.type === 'heading' && token.depth <= deepest
      ? [{ level: token.depth, label: token.text.replace(/[*`]/g, '').replace(/\[([^\]]+)\]\([^)]*\)/g, '$1') }]
      : []
  )
}
