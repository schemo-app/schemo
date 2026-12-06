import { computed, ref, watch, nextTick } from 'vue'
import { t } from '../i18n'
import { isComposing } from '../lib/keys'

export type SearchKind = 'tree' | 'text' | 'map' | 'list'

/** A text viewer's steps through its matches. */
export type TextViewer = { next: () => void; prev: () => void }

// The search of the response row: one query and one field for every reading that has something to
// search. A reading with nothing to search closes the field.
export function useResponseSearch(opts: {
  kind: () => SearchKind | null
  /** How many the tree, the map or the list on screen found for the query — the text counts its own. */
  matches: (query: string) => number
  textViewer: () => TextViewer | null | undefined
  /** The search field once it is drawn: opening the search focuses it. */
  field: () => HTMLInputElement | null | undefined
}) {
  const query = ref('')
  const searching = ref(false)
  // How many the text viewer found and which one is selected.
  const stats = ref({ count: 0, index: 0 })

  function setStats(next: { count: number; index: number }) {
    stats.value = next
  }

  const searchable = computed(() => opts.kind() !== null)

  // Beside the field: what the query left, or which match of the text is selected.
  const count = computed(() => {
    if (!query.value.trim()) return ''
    switch (opts.kind()) {
      case 'tree':
      case 'map':
      case 'list':
        return t('response.searchFound', { n: opts.matches(query.value) })
      case 'text':
        return stats.value.count
          ? `${stats.value.index + 1} / ${stats.value.count}`
          : t('response.text.noMatches')
      default:
        return ''
    }
  })

  function open() {
    searching.value = true
    void nextTick(() => opts.field()?.focus())
  }

  function close() {
    searching.value = false
    query.value = ''
  }

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      close()
    } else if (e.key === 'Enter' && !isComposing(e) && opts.kind() === 'text') {
      e.preventDefault()
      if (e.shiftKey) opts.textViewer()?.prev()
      else opts.textViewer()?.next()
    }
  }

  // A reading with nothing to search closes the field.
  watch(() => opts.kind(), () => {
    if (!searchable.value) close()
  })

  return { query, searching, setStats, searchable, count, open, close, onKey }
}
