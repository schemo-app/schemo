import { computed, onBeforeUnmount, ref, watch } from 'vue'
import type { RecordView } from '../lib/requestRecord'
import { allResources, resourceMatchesQuery } from '../lib/jsonapi'
import { responseSearchable, searchResponse } from '../lib/intents'
import { useCommands } from './useCommands'
import { useResponseSearch, type SearchKind, type Stepper } from './useResponseSearch'
import type { useResponseView } from './useResponseView'
import { t } from '../i18n'

type ResponseView = ReturnType<typeof useResponseView>

/**
 * The response row's search, fitted to the reading on screen: what kind of search it offers,
 * what the field says, and how many the reading found. The menu's "search the response" row
 * opens it, and is offered only while there is something to search.
 */
export function useResponseFinder(opts: {
  record: () => RecordView
  view: ResponseView
  stepper: () => Partial<Stepper> | null | undefined
  field: () => HTMLInputElement | null | undefined
}) {
  const { activeTab, reader, doc } = opts.view
  const { hint } = useCommands()

  // What the reader on screen found for the query: each one reports its own count. One that is
  // stepped through reports its stats, and a JSON:API tree is counted here, by the resources the query names.
  const matchCount = ref(0)

  function matches(query: string): number {
    if (activeTab.value !== 'body' || reader.value !== 'tree' || !doc.value) return matchCount.value
    const needle = query.trim().toLowerCase()
    return allResources(doc.value).filter((resource) => resourceMatchesQuery(resource, needle)).length
  }

  // The body, the headers and the cookies have something to search; the timings and the scripts are
  // numbers and a report, and the sent request is a snapshot of what went out.
  const kind = computed<SearchKind | null>(() => {
    if (activeTab.value === 'headers' || activeTab.value === 'cookies') return 'list'
    if (activeTab.value !== 'body' || opts.record().responseBinary) return null
    // A table and a JSON:API document keep only the rows and the resources the query names.
    return reader.value === 'table' || (doc.value && reader.value !== 'raw') ? 'list' : 'steps'
  })

  // What the field says about itself: a JSON:API document is searched by its own words, and any other
  // reader by a key or a value.
  const placeholder = computed(() => {
    if (activeTab.value === 'body' && reader.value === 'table') return t('response.table.filter')
    if (activeTab.value === 'headers') return t('response.searchHeaders')
    if (activeTab.value === 'cookies') return t('response.searchCookies')
    if (reader.value === 'raw') return t('response.text.searchPlaceholder')
    if (!doc.value) return t('response.searchGeneric')
    return reader.value === 'map' ? t('json.mapSearch') : t('response.searchPlaceholder')
  })

  const search = useResponseSearch({ kind: () => kind.value, matches, stepper: opts.stepper, field: opts.field })

  const title = computed(() => {
    const shortcut = hint('find')
    return shortcut ? t('response.search', { shortcut }) : t('common.search')
  })

  // The menu's own row for this: the counter is what asks, and the flag is what the row reads — it
  // stands false while no answer is on screen, so the row is never offered for nothing to search.
  searchResponse.on(() => {
    if (search.searchable.value) search.open()
  })
  watch(search.searchable, (on) => (responseSearchable.value = on), { immediate: true })
  onBeforeUnmount(() => (responseSearchable.value = false))

  return { ...search, matchCount, placeholder, title }
}
