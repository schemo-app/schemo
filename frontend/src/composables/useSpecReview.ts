import { computed, ref, watch } from 'vue'
import { useTransferStore } from '../stores/transfer'
import { useCollectionsStore } from '../stores/collections'
import { editorsOf } from '../stores/content'
import { findCollection, requestIds } from '../lib/collectionTree'
import { t } from '../i18n'
import { Specs, type SpecReview } from '../../bindings/schemo/internal/convert'
import type { Item } from '../../bindings/schemo/internal/convert/merge'
import { SpecKind } from '../../bindings/schemo/internal/domain'

const disputed = (item: Item) => item.changes?.some((change) => change.conflict) ?? false

// One list: what has something to choose first, then other changes, then new and gone requests.
function rowsOf(answer: SpecReview): Item[] {
  const { added, changed, removed, settings, environments } = answer.review
  const updated = [...(settings ? [settings] : []), ...(environments ?? []), ...(changed ?? [])]
  return [
    ...updated.filter(disputed),
    ...updated.filter((item) => !disputed(item)),
    ...(added ?? []),
    ...(removed ?? []),
  ]
}

/**
 * Updating a collection from its API spec: where the spec comes from, the review of what it
 * changes, which changes to take and which side wins each conflict, and applying the choice.
 * The collection is the one the transfer store asks about; a new one starts over.
 */
export function useSpecReview() {
  const transfer = useTransferStore()
  const collections = useCollectionsStore()

  const open = computed(() => transfer.specCollection !== '')
  const review = ref<SpecReview | null>(null)
  const choosing = ref(false)
  const via = ref<'file' | 'url'>('file')
  const url = ref('')
  const checked = ref(new Set<string>())
  const takeFile = ref(new Set<string>())
  const expanded = ref(new Set<string>())
  const applying = ref(false)

  // An answer to an earlier question must not land in a dialog that has moved on.
  let latest = 0

  watch(() => transfer.specCollection, (id) => void start(id), { immediate: true })

  async function start(id: string) {
    const turn = ++latest
    review.value = null
    choosing.value = false
    via.value = 'file'
    url.value = ''
    if (!id) return
    const source = await transfer.specSource(id)
    if (turn !== latest) return
    if (!source) {
      choosing.value = true
      return
    }
    if (source.kind === SpecKind.SpecURL) {
      via.value = 'url'
      url.value = source.location
    }
    await show(() => Specs.ReviewLinked(id))
  }

  // A review that did not come (a failed read, a closed file dialog) leaves the choice of source.
  async function show(read: () => Promise<SpecReview | null>) {
    const turn = ++latest
    choosing.value = false
    review.value = null
    const answer = await transfer.specReview(read)
    if (turn !== latest) return
    if (!answer) {
      choosing.value = true
      return
    }
    checked.value = new Set(rowsOf(answer).filter((item) => item.selected).map((item) => item.id))
    takeFile.value = new Set()
    expanded.value = new Set()
    review.value = answer
  }

  const rows = computed(() => (review.value ? rowsOf(review.value) : []))
  const conflicted = computed(() => rows.value.filter(disputed).map((item) => item.id))

  const inside = computed(() => {
    const level = findCollection(collections.tree, transfer.specCollection)
    return requestIds(level ? [level] : [])
  })
  const unsaved = computed(() =>
    editorsOf(inside.value)
      .filter((editor) => editor.unsaved.value)
      .map((editor) => editor.node.value?.node.name ?? '')
  )

  function chooseSource() {
    latest++
    review.value = null
    choosing.value = true
  }

  function pickFile() {
    const id = transfer.specCollection
    if (transfer.busy) return
    void show(() => Specs.PickFile(id, t('spec.title')))
  }

  function dropFile([path]: string[]) {
    const id = transfer.specCollection
    if (transfer.busy || !path) return
    void show(() => Specs.ReviewFile(id, path))
  }

  function readUrl() {
    const id = transfer.specCollection
    const address = url.value.trim()
    if (transfer.busy || !address) return
    void show(() => Specs.ReviewURL(id, address))
  }

  const primary = computed(() => {
    if (choosing.value) return via.value === 'url' ? t('spec.load') : ''
    if (!review.value) return ''
    return rows.value.length ? t('spec.update') : t('spec.done')
  })
  const ready = computed(() => {
    if (transfer.busy || applying.value) return false
    if (choosing.value) return url.value.trim() !== ''
    if (!review.value) return false
    // With nothing to change, finishing only remembers the file.
    return !rows.value.length || (checked.value.size > 0 && !unsaved.value.length)
  })

  async function commit() {
    if (!ready.value) return
    if (choosing.value) {
      readUrl()
      return
    }
    const found = review.value
    if (!found) return
    applying.value = true
    try {
      const theirs = rows.value
        .filter((item) => takeFile.value.has(item.id))
        .flatMap((item) => (item.changes ?? []).filter((change) => change.conflict).map((change) => change.id))
      const choices = { selected: [...checked.value], theirs }
      if (await transfer.specApply(found.token, choices, editorsOf(inside.value))) {
        transfer.closeTransfer()
      } else {
        // The token is spent, so the next attempt reads the source again.
        chooseSource()
      }
    } finally {
      applying.value = false
    }
  }

  return {
    transfer, open, review, choosing, via, url, checked, takeFile, expanded, applying,
    rows, conflicted, unsaved, primary, ready,
    chooseSource, pickFile, dropFile, readUrl, commit,
  }
}
