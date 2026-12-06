import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { Browser } from '@wailsio/runtime'
import type { ActivityPeriod, PublicationDetails } from '../../bindings/schemo/internal/domain'
import { Publications } from '../../bindings/schemo/internal/cloud'
import { usePublicationsStore, type PublicationSection } from '../stores/publications'
import { useCollectionsStore } from '../stores/collections'
import { useTabsStore } from '../stores/tabs'
import { useWorkspacesStore } from '../stores/workspaces'
import { callOrToast } from '../lib/calls'
import { copyToClipboard } from '../lib/clipboard'
import { changeNotes, momentText, pageName, passwordFits, visibilityLabel } from '../lib/publicationText'
import { useWorkspaceSnapshot } from './useWorkspaceSnapshot'
import { useToast } from './useToast'
import { t } from '../i18n'

/**
 * The publications page: which live page is open, what it is missing, its
 * details and versions, and the actions on it. Opening the page loads and
 * refreshes every publication, then marks what each one lacks.
 */
export function usePublicationPage() {
  const publications = usePublicationsStore()
  const collections = useCollectionsStore()
  const tabs = useTabsStore()
  const toast = useToast()
  const workspaces = useWorkspacesStore()
  const details = useWorkspaceSnapshot<PublicationDetails | null>(null)
  const restoring = ref(0)
  const initializing = ref(publications.pages.length === 0)
  const opening = ref(true)
  let closed = false

  const selected = computed({
    get: () => publications.selectedCollection,
    set: (id: string) => { publications.selectedCollection = id },
  })
  const section = computed({
    get: () => publications.section,
    set: (value: PublicationSection) => { publications.section = value },
  })

  onMounted(async () => {
    try {
      await publications.load()
      if (closed) return
      await publications.refresh()
      if (closed) return
      await publications.markAll(publications.pages.map((page) => page.collectionId))
    } finally {
      initializing.value = false
    }
  })

  const live = computed(() => publications.pages.filter((page) => page.status === 'active' && !page.pendingUnpublish))

  const current = computed(() => {
    const list = live.value
    return list.find((page) => page.collectionId === selected.value) ?? list[0] ?? null
  })

  // The badge counts requests the page is missing, read from this device's own mark.
  const rows = computed(() =>
    live.value.map((page) => {
      const mark = publications.markOf(page.collectionId)
      return {
        id: page.collectionId,
        name: pageName(collections.tree, page.collectionId, page.slug),
        meta: `${visibilityLabel(page.visibility)} · v${page.revision ?? 0}`,
        behind: mark?.behind === true,
        missing: mark?.changes?.length ?? 0,
      }
    })
  )

  const mark = computed(() => (current.value ? publications.markOf(current.value.collectionId) : null))
  const behind = computed(() => publications.collection === current.value?.collectionId ? publications.behind : mark.value?.behind === true)
  const notes = computed(() => behind.value ? changeNotes(publications.changes) : [])
  const editable = computed(() => !!current.value?.canManage && workspaces.canWrite)
  const disabled = computed(() => !editable.value || publications.busy || publications.reading || restoring.value !== 0)
  const passwordOk = computed(() => publications.visibility !== 'password' || passwordFits(publications.password) || (!publications.password && current.value?.visibility === 'password'))
  const pending = computed(() => behind.value || publications.visibility !== current.value?.visibility || publications.passwordChanged)
  const versions = computed(() => details.state.value?.versions ?? [])

  const sections = computed(() => [
    { key: 'summary', label: t('publications.sectionSummary'), count: '' },
    { key: 'changes', label: t('publications.changes'), count: notes.value.length || '' },
    { key: 'versions', label: t('publications.versions'), count: versions.value.length || '' },
    { key: 'access', label: t('publications.sectionAccess'), count: '' },
    { key: 'look', label: t('publications.sectionLook'), count: '' },
  ])

  const meta = computed(() => {
    const page = current.value
    return page ? [`v${page.revision ?? 0}`, momentText(page.updatedAt ?? 0)].filter(Boolean).join(' · ') : ''
  })

  const updateLabel = computed(() => {
    if (publications.busy) return t('publications.updating')
    return behind.value ? t('publications.updateTo', { n: (current.value?.revision ?? 0) + 1 }) : t('common.save')
  })

  // A new revision of the same page only rereads its details; another page reopens the editor.
  watch(() => [current.value?.collectionId, current.value?.revision] as const, async ([collectionId], previous) => {
    if (!collectionId) { publications.closeShare(); return }
    if (collectionId === previous?.[0]) { void readDetails(); return }
    opening.value = true
    details.reset()
    const signal = details.signal()
    await Promise.all([publications.edit(collectionId), readDetails()])
    if (!signal.aborted) opening.value = false
  }, { immediate: true })
  watch(() => publications.period, () => { void readDetails() })
  onUnmounted(() => {
    closed = true
    publications.closeShare()
  })

  async function readDetails() {
    const page = current.value
    if (page) await callOrToast(details.take(Publications.Details(page.collectionId, publications.period)), 'publications.readFailed')
  }

  async function restore(revision: number) {
    const page = current.value
    if (!page || disabled.value) return
    restoring.value = revision
    const signal = details.signal()
    try {
      const restored = await callOrToast(Publications.Restore(workspaces.activeId, page.collectionId, revision).cancelOn(signal), 'publications.restoreFailed')
      if (!restored || signal.aborted) return
      await publications.markAll(Object.keys(publications.marks))
      if (!signal.aborted) await publications.load()
    } finally { restoring.value = 0 }
  }

  function pickPeriod(value: ActivityPeriod) {
    publications.period = value
  }

  function openPage() {
    const url = current.value?.url
    if (url) void Browser.OpenURL(url)
  }

  async function copy() {
    const url = current.value?.url
    if (url && (await copyToClipboard(url))) toast.show(t('publications.copied'))
  }

  function openCollection() {
    const page = current.value
    if (page) void tabs.openCollection(page.collectionId)
  }

  function openRequest(id: string) {
    void tabs.openNode(id)
  }

  async function update() {
    if (disabled.value || !passwordOk.value) return
    if (await publications.publish(true)) await readDetails()
  }

  return {
    publications, details, restoring, initializing, opening, selected, section,
    live, current, rows, behind, notes, editable, disabled, passwordOk, pending, versions, sections, meta, updateLabel,
    readDetails, restore, pickPeriod, openPage, copy, openCollection, openRequest, update,
  }
}
