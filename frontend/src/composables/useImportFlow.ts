import { computed, ref, watch } from 'vue'
import { useTimeoutFn } from '@vueuse/core'
import type { IconName } from '../components/ui/Icon.vue'
import { useCollectionsStore } from '../stores/collections'
import { useTransferStore, type TransferFormat } from '../stores/transfer'
import { requestCount } from '../lib/collectionTree'
import { formatBytes, t } from '../i18n'
import type { Collection } from '../../bindings/schemo/internal/domain'
import type { Preview } from '../../bindings/schemo/internal/convert'

/** Where an import reads from: a format Go converts, or another workspace of the person's. */
export type ImportSource = TransferFormat | 'ws'
/** How a format's text arrives: a file, an address, or a paste. */
export type ImportVia = 'file' | 'url' | 'paste'

export const IMPORT_SOURCES: { id: ImportSource; mark: IconName | 'logo'; vias: ImportVia[] }[] = [
  { id: 'ws', mark: 'Copy', vias: [] },
  { id: 'page', mark: 'Globe', vias: ['url'] },
  { id: 'schemo', mark: 'logo', vias: ['file'] },
  { id: 'postman', mark: 'FileText', vias: ['file', 'url'] },
  { id: 'insomnia', mark: 'FileText', vias: ['file'] },
  { id: 'openapi', mark: 'FileText', vias: ['file', 'url'] },
  { id: 'har', mark: 'FileText', vias: ['file'] },
  { id: 'curl', mark: 'SquareCode', vias: ['paste'] },
]

/** The import dialog's steps: a source picked from the list, its text read into a preview (a
 *  file, an address or a paste), the place it lands, and the import of what the preview names. */
export function useImportFlow() {
  const transfer = useTransferStore()
  const collections = useCollectionsStore()

  const source = ref<ImportSource | null>(null)
  const via = ref<ImportVia>('file')
  // What Go last read: the token is good once, and the card and the button count what it names.
  const preview = ref<Preview | null>(null)
  const importing = ref(false)
  // A read answered after the dialog moved on would import the wrong thing.
  let latestRead = 0
  const url = ref('')
  const curl = ref('')
  const target = ref('')
  const workspaceId = ref('')
  const picked = ref<Record<string, boolean>>({})

  const current = computed(() => IMPORT_SOURCES.find((row) => row.id === source.value) ?? null)
  const vias = computed(() => current.value?.vias ?? [])
  const viaOptions = computed(() =>
    vias.value.map((one) => ({ value: one, label: one === 'file' ? t('transfer.file') : t('transfer.byUrl') }))
  )
  // The source as a format Go reads; the workspace screen has none.
  const format = computed<TransferFormat | null>(() => {
    const id = source.value
    return id && id !== 'ws' ? id : null
  })
  // A paste arrives a keystroke at a time, so it is read behind a pause.
  const pause = useTimeoutFn(() => void previewCurl(), 400, { immediate: false })

  const otherWorkspaces = computed(() => transfer.sources.filter((one) => !one.active))
  const workspaceOptions = computed(() => otherWorkspaces.value.map((one) => ({ id: one.id, label: one.name })))
  const workspace = computed(
    () => otherWorkspaces.value.find((one) => one.id === workspaceId.value) ?? otherWorkspaces.value[0] ?? null
  )
  const pickedIds = computed(() =>
    (workspace.value?.collections ?? []).filter((one) => picked.value[one.id]).map((one) => one.id)
  )

  const title = computed(() => {
    const id = source.value
    if (!id) return t('transfer.import')
    if (id === 'ws') return t('transfer.fromWorkspace')
    return t('transfer.from', { source: t(`transfer.source.${id}`) })
  })

  const nameOf = (id: ImportSource) => t(`transfer.source.${id}`)

  function hintOf(id: ImportSource) {
    return id === 'ws' ? t('counts.workspaces', otherWorkspaces.value.length) : t(`transfer.source.${id}Hint`)
  }

  // Only the sources read from a file say what a file may be; a paste has no drop zone to label, and
  // a page is an address rather than a file.
  const accept = computed(() => {
    const id = source.value
    if (!id || id === 'ws' || id === 'curl' || id === 'page') return ''
    return t(`transfer.accept.${id}`)
  })

  const found = computed(() => {
    const read = preview.value
    if (!read) return ''
    const folders = read.folders
      ? ` ${t('transfer.inFolders', { n: t('counts.folders', read.folders) })}`
      : ''
    return `${formatBytes(read.size)} · ${t('counts.requests', read.requests)}${folders}`
  })

  // Go names a link's preview by its address, which stands in the field above: the card keeps the last part.
  const linkName = computed(() => {
    const address = preview.value?.file?.trim() ?? ''
    return address.replace(/[?#].*$/, '').split('/').filter(Boolean).pop() || address
  })

  // Nothing but an address read and the import itself is in flight on this screen, so the store's
  // count says the address is still being read.
  const readingUrl = computed(() => via.value === 'url' && transfer.busy && !importing.value)

  const urlPlaceholder = computed(() => {
    if (source.value === 'openapi') return 'https://api.example.com/openapi.yaml'
    if (source.value === 'page') return 'https://pages.example.com/petstore'
    return 'https://www.postman.com/collections/…'
  })

  // Every place a collection can land, nested folders included, counted over the whole subtree.
  const places = computed(() => {
    const out: { id: string; label: string }[] = []
    const walk = (list: Collection[]) => {
      for (const row of list) {
        out.push({ id: row.id, label: `${row.name} · ${t('counts.requests', requestCount(row))}` })
        walk(row.children ?? [])
      }
    }
    walk(collections.tree)
    return out
  })

  const newName = computed(() => {
    if ((preview.value?.collections ?? 0) > 1) return t('transfer.separate')
    if (preview.value?.name) return t('transfer.newCollection', { name: preview.value.name })
    if (source.value === 'curl') {
      return t('transfer.newCollection', { name: t('transfer.fromCurl') })
    }
    return t('transfer.newCollectionPlain')
  })

  const targets = computed(() => {
    const top = source.value === 'ws' ? t('transfer.separate') : newName.value
    return [{ id: '', label: top }, ...places.value]
  })

  const ready = computed(() => {
    if (transfer.busy || importing.value) return false
    if (source.value === 'ws') return pickedIds.value.length > 0
    const read = preview.value
    if (!read) return false
    return via.value !== 'paste' || read.requests > 0
  })

  const primaryLabel = computed(() => {
    if (source.value === 'ws') {
      return t('transfer.importCollections', { n: t('counts.collections', pickedIds.value.length) })
    }
    const read = preview.value
    return read && read.requests > 0
      ? t('transfer.doImportCount', { n: read.requests })
      : t('transfer.doImport')
  })

  // Reset before consuming a link, so opening the dialog cannot discard its preview.
  watch(
    [() => transfer.importOpen, () => transfer.linkedPage],
    ([open, page], previous) => {
      if (!open || !previous?.[0]) {
        pause.stop()
        forgetPreview()
        if (!open) return
        source.value = null
        via.value = 'file'
        url.value = ''
        curl.value = ''
        target.value = places.value.some((place) => place.id === transfer.importParent)
          ? transfer.importParent
          : ''
        workspaceId.value = ''
        picked.value = {}
        void transfer.loadWorkspaces()
      }
      if (page) openLinked(page)
    },
    { immediate: true }
  )

  // The shown preview goes, as the field under it changes; a read still on its way may land.
  function dropPreview() {
    preview.value = null
  }

  function forgetPreview() {
    latestRead++
    preview.value = null
  }

  // Takes the answer of a read as the preview, unless the dialog has moved on or asked again since.
  async function showPreview(read: Promise<Preview | null>) {
    const ticket = ++latestRead
    const answer = await read
    if (answer && ticket === latestRead) preview.value = answer
  }

  function openLinked(page: string) {
    transfer.linkedPage = ''
    source.value = 'page'
    via.value = 'url'
    forgetPreview()
    url.value = page
    void readUrl()
  }

  function open(row: { id: ImportSource; vias: ImportVia[] }) {
    source.value = row.id
    via.value = row.vias[0] ?? 'file'
    forgetPreview()
    if (row.id !== 'ws') return
    picked.value = {}
    void transfer.loadWorkspaces()
  }

  function back() {
    source.value = null
    forgetPreview()
  }

  // A preview names what Go read, so it does not survive a move to another via.
  function pickVia(next: ImportVia) {
    if (via.value === next) return
    via.value = next
    forgetPreview()
  }

  function toggle(id: string) {
    picked.value = { ...picked.value, [id]: !picked.value[id] }
  }

  function pickWorkspace(id = '') {
    workspaceId.value = id
    picked.value = {}
  }

  async function pickFile() {
    const id = format.value
    if (!id || transfer.busy) return
    await showPreview(transfer.pickImport(id, title.value))
  }

  async function readUrl() {
    const id = format.value
    const address = url.value.trim()
    if (!id || !address) return
    await showPreview(transfer.previewUrl(id, address))
  }

  // A half-written command reads as nothing, and the last preview that did read stays rather than
  // blinking out under the button.
  async function previewCurl() {
    const id = format.value
    const text = curl.value
    if (id !== 'curl' || !text.trim()) return
    await showPreview(transfer.previewText(id, text, '', true))
  }

  function readFile([path]: string[]) {
    const id = format.value
    if (!transfer.importOpen || transfer.busy || via.value !== 'file' || !id || !path) return
    void showPreview(transfer.previewPath(id, path))
  }

  async function commit() {
    if (!ready.value) return
    importing.value = true
    try {
      if (source.value === 'ws') {
        const chosen = workspace.value
        if (!chosen) return
        const done = await transfer.importFromWorkspace(
          chosen.id,
          pickedIds.value,
          target.value,
          chosen.name
        )
        if (done) transfer.closeTransfer()
        return
      }
      const read = preview.value
      if (!read) return
      if (await transfer.apply(read.token, target.value, t('transfer.fromCurl'))) {
        transfer.closeTransfer()
      }
    } finally {
      importing.value = false
    }
  }

  return {
    source, via, vias, viaOptions, preview, importing, url, curl, target, picked, pause,
    otherWorkspaces, workspaceOptions, workspace, title, nameOf, hintOf, accept, found, linkName,
    readingUrl, urlPlaceholder, targets, ready, primaryLabel,
    dropPreview, open, back, pickVia, toggle, pickWorkspace, pickFile, readUrl, readFile, commit,
  }
}

export type ImportFlow = ReturnType<typeof useImportFlow>
