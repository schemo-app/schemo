import { computed, ref, watch, nextTick } from 'vue'
import { t } from '../i18n'
import { isComposing } from '../lib/keys'

/** A reading is stepped through match by match, or it is left with only what the query found. */
export type SearchKind = 'steps' | 'list'

/** A reading's steps through its matches. */
export type Stepper = { next: () => void; prev: () => void }

// The search of the response row: one query and one field for every reading that has something to
// search. A reading with nothing to search closes the field.
export function useResponseSearch(opts: {
  kind: () => SearchKind | null
  /** How many the list on screen kept for the query. */
  matches: (query: string) => number
  stepper: () => Partial<Stepper> | null | undefined
  /** The search field once it is drawn: opening the search focuses it. */
  field: () => HTMLInputElement | null | undefined
}) {
  const query = ref('')
  const searching = ref(false)
  // How many the stepped reading found and which one is selected.
  const stats = ref({ count: 0, index: 0 })

  function setStats(next: { count: number; index: number }) {
    stats.value = next
  }

  const searchable = computed(() => opts.kind() !== null)

  // Beside the field: what the query left, or which match is selected.
  const count = computed(() => {
    if (!query.value.trim()) return ''
    if (opts.kind() === 'list') return t('response.searchFound', { n: opts.matches(query.value) })
    if (!stats.value.count) return t('response.text.noMatches')
    return `${stats.value.index + 1} / ${stats.value.count}`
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
    } else if (e.key === 'Enter' && !isComposing(e) && opts.kind() === 'steps') {
      e.preventDefault()
      if (e.shiftKey) opts.stepper()?.prev?.()
      else opts.stepper()?.next?.()
    }
  }

  // A reading with nothing to search closes the field.
  watch(() => opts.kind(), () => {
    if (!searchable.value) close()
  })

  return { query, searching, setStats, searchable, count, open, close, onKey }
}
