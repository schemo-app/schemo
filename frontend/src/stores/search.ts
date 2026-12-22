import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { useTimeoutFn } from '@vueuse/core'
import {
  SearchKind,
  SearchTarget,
  type SearchGroup,
  type SearchHit,
} from '../../bindings/schemo/internal/domain'
import { System } from '../../bindings/schemo/internal/app'
import { History } from '../../bindings/schemo/internal/request'
import { Search } from '../../bindings/schemo/internal/workspace'
import type { IconName } from '../components/ui/Icon.vue'
import { kindLabel } from '../lib/searchKinds'
import { callOrToast } from '../lib/calls'
import { t } from '../i18n'
import { useCollectionsStore } from './collections'
import { useEnvironmentsStore } from './environments'
import { useRecordsStore } from './records'
import { useTabsStore } from './tabs'
import { useTransferStore } from './transfer'

export interface Command {
  id: string
  label: string
  icon: IconName
}

export interface PaletteRow {
  hit: SearchHit | null
  command: Command | null
}

export interface Section {
  kind: SearchKind
  label: string
  total: number
  rows: PaletteRow[]
}

export const useSearchStore = defineStore('search', () => {
  const open = ref(false)
  const text = ref('')
  const kind = ref<SearchKind | null>(null)
  const groups = ref<SearchGroup[]>([])
  const activeIndex = ref(0)

  // A leading '>' switches the palette to commands.
  const query = computed(() => text.value.replace(/^\s*>/, '').trim())
  const commandsMode = computed(() => text.value.trimStart().startsWith('>'))
  const recent = computed(
    () => query.value === '' && (kind.value === null || kind.value === SearchKind.SearchHistory)
  )

  const commands = computed<Command[]>(() => {
    const all: Command[] = [
      { id: 'new-request', label: t('search.commands.newRequest'), icon: 'Plus' },
      { id: 'import-collection', label: t('search.commands.importCollection'), icon: 'Upload' },
      { id: 'export-collection', label: t('search.commands.exportCollection'), icon: 'Download' },
      { id: 'environments', label: t('search.commands.environments'), icon: 'Globe' },
      { id: 'settings', label: t('search.commands.settings'), icon: 'Settings2' },
    ]
    const needle = query.value.toLowerCase()
    return needle ? all.filter((command) => command.label.toLowerCase().includes(needle)) : all
  })

  const sections = computed<Section[]>(() => {
    const out: Section[] = []
    if (!commandsMode.value) {
      for (const group of groups.value) {
        if (kind.value !== null && group.kind !== kind.value) continue
        const hits = group.hits ?? []
        if (hits.length === 0) continue
        const history = recent.value && group.kind === SearchKind.SearchHistory
        out.push({
          kind: group.kind,
          label: history ? t('search.recent') : kindLabel(group.kind),
          total: group.total,
          rows: hits.map((hit) => ({ hit, command: null })),
        })
      }
    }
    const wanted = kind.value === null || kind.value === SearchKind.SearchAction
    if (wanted && commands.value.length > 0) {
      out.push({
        kind: SearchKind.SearchAction,
        label: kindLabel(SearchKind.SearchAction),
        total: commands.value.length,
        rows: commands.value.map((command) => ({ hit: null, command })),
      })
    }
    return out
  })

  const rows = computed(() => sections.value.flatMap((section) => section.rows))
  const active = computed(() => rows.value[activeIndex.value] ?? null)

  // The pause before a query goes out, and the number of the latest one: an answer to a query that
  // has since been typed over is dropped.
  const wait = useTimeoutFn(() => void ask(), 120, { immediate: false })
  let generation = 0

  function openPalette() {
    open.value = true
    text.value = ''
    kind.value = null
    activeIndex.value = 0
    void ask()
  }

  function close() {
    open.value = false
    wait.stop()
  }

  function setText(next: string) {
    text.value = next
    wait.start()
  }

  // The same chip again turns the filter off.
  function setKind(next: SearchKind | null) {
    kind.value = kind.value === next ? null : next
    void ask()
  }

  let latest = Promise.resolve()

  function ask() {
    latest = find()
    return latest
  }

  async function find() {
    const myTurn = ++generation
    const result = await callOrToast(Search.Find({ text: query.value, kind: kind.value }), 'search.failed')
    if (myTurn !== generation || result === undefined) return
    groups.value = result.groups ?? []
    activeIndex.value = 0
  }

  // Wraps around at either end.
  function move(step: number) {
    const count = rows.value.length
    if (count > 0) activeIndex.value = (activeIndex.value + step + count) % count
  }

  /** Opens what the typed query finds first or the arrows picked, waiting for an answer on its way. */
  async function activateCurrent(background = false) {
    if (wait.isPending.value) {
      wait.stop()
      void ask()
    }
    await latest
    if (open.value) await activate(active.value, background)
  }

  async function activate(row: PaletteRow | null, background = false) {
    if (!row) return
    if (!background) close()
    if (row.command) return run(row.command)
    const hit = row.hit
    if (!hit) return

    // "In the background" is the ⌘-open staged one further: the tab is kept and the work area stays
    // on the tab it was on, so the palette can hand over several things in a row.
    const keep = background
    const records = useRecordsStore()
    switch (hit.open.target) {
      case SearchTarget.TargetRequest:
      case SearchTarget.TargetCollection: {
        const collections = useCollectionsStore()
        collections.reveal(hit.open.id)
        await collections.select(hit.open.id, keep, background)
        break
      }
      case SearchTarget.TargetEnvironment:
        await useEnvironmentsStore().setActive(hit.open.id)
        break
      case SearchTarget.TargetVariable:
        useEnvironmentsStore().openSheet({ envId: hit.open.scope || null, varName: hit.title })
        break
      case SearchTarget.TargetHistory: {
        // Older than the list on screen is still in the history; one deleted since is not.
        if (!(await callOrToast(History.Record(hit.open.id), 'response.openFailed'))) break
        await records.selectRecord(hit.open.id, keep, background)
        break
      }
    }
  }

  function run(command: Command) {
    switch (command.id) {
      case 'new-request':
        useTabsStore().newTab()
        break
      case 'import-collection':
        useTransferStore().askImport()
        break
      case 'export-collection':
        useTransferStore().askExport(useCollectionsStore().collectionId ?? '')
        break
      case 'environments':
        useEnvironmentsStore().openSheet()
        break
      case 'settings':
        void System.ShowSettings('')
        break
    }
  }

  return {
    open,
    text,
    kind,
    groups,
    activeIndex,
    query,
    recent,
    commands,
    sections,
    rows,
    active,
    openPalette,
    close,
    setText,
    setKind,
    ask,
    move,
    activate,
    activateCurrent,
    run,
  }
})
