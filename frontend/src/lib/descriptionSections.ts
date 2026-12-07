import { markdownHeadings } from './markdown'
import type english from '../i18n/locales/en.json'

type Collections = typeof english.collections
const KEYS = ['docsAuthorization', 'docsErrors', 'docsLimits'] as const

// A heading opens a section when it is the section's title in any language the app speaks, or one of
// the other names that language gives it: Go reads the same catalogues when it publishes the page.
const catalogues = Object.values(import.meta.glob<Collections>('../i18n/locales/*.json', { eager: true, import: 'collections' }))

const sections = KEYS.map(key => ({
  title: `collections.${key}` as const,
  text: `collections.${key}Hint` as const,
  names: new Set(catalogues.flatMap(said => [said[key], ...said[`${key}Also`].split(',')]).map(normalName).filter(Boolean)),
}))

function normalName(title: string): string {
  return title.trim().replace(/\s+/g, ' ').toLowerCase()
}

export function missingDescriptionSections(markdown: string) {
  const headings = markdownHeadings(markdown, 2).filter(heading => heading.level === 2)
  return sections.filter(section => !headings.some(heading => section.names.has(normalName(heading.label))))
}
