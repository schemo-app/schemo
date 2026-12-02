<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { Browser } from '@wailsio/runtime'
import { DropdownMenuRoot as DropdownMenu, DropdownMenuTrigger, TabsRoot as Tabs } from 'reka-ui'
import Icon from '../ui/Icon.vue'
import Spinner from '../ui/Spinner.vue'
import PageIntro from '../ui/PageIntro.vue'
import TabText from '../ui/TabText.vue'
import TabsList from '../ui/TabsList.vue'
import TabsTrigger from '../ui/TabsTrigger.vue'
import DropdownMenuContent from '../ui/DropdownMenuContent.vue'
import DropdownMenuItem from '../ui/DropdownMenuItem.vue'
import DropdownMenuSeparator from '../ui/DropdownMenuSeparator.vue'
import PublicationSwitcher from './PublicationSwitcher.vue'
import PublicationSummary from './PublicationSummary.vue'
import PublicationChangeRows from './PublicationChangeRows.vue'
import PublicationLink from './PublicationLink.vue'
import PublicationFields from './PublicationFields.vue'
import PublicationOptions from './PublicationOptions.vue'
import PublicationPassword from './PublicationPassword.vue'
import type { ActivityPeriod, PublicationDetails } from '../../../bindings/schemo/internal/domain'
import { Publications } from '../../../bindings/schemo/internal/cloud'
import { usePublicationsStore, type PublicationSection } from '../../stores/publications'
import { useCollectionsStore } from '../../stores/collections'
import { useTabsStore } from '../../stores/tabs'
import { useWorkspacesStore } from '../../stores/workspaces'
import { callOrToast } from '../../lib/calls'
import { useWorkspaceSnapshot } from '../../composables/useWorkspaceSnapshot'
import { useToast } from '../../composables/useToast'
import { copyToClipboard } from '../../lib/clipboard'
import { changeNotes, momentText, pageName, passwordFits, visibilityLabel } from '../../lib/publicationText'
import { versionNote } from '../../lib/publicationStats'
import { PASSWORD } from '../../lib/layout'
import { t } from '../../i18n'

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
</script>

<template>
  <div class="pubs-page">
    <template v-if="live.length === 0">
      <header class="pubs-head lined">
        <span class="pubs-title">{{ t('publications.title') }}</span>
      </header>
      <div class="pubs-empty">
        <Spinner v-if="initializing || publications.loading" class="text-accent" />
        <PageIntro v-else icon="Radio" :title="t('publications.emptyTitle')" :text="t('publications.emptyHint')" />
      </div>
    </template>

    <template v-else-if="current">
      <header class="pubs-head">
        <span class="pubs-title">{{ t('publications.title') }}</span>
        <PublicationSwitcher :rows="rows" :selected="current.collectionId" @select="selected = $event" />
        <span class="pubs-meta">{{ meta }}</span>
        <span class="pubs-gap"></span>
        <button v-if="notes.length" type="button" class="pending-link" @click="section = 'changes'">
          <span class="pending-dot"></span>{{ t('publications.changes') }} · {{ notes.length }}
        </button>
        <button type="button" class="open-page" @click="openPage">{{ t('publications.openPage') }}</button>
        <button v-if="pending && editable" type="button" class="update" :disabled="disabled || !passwordOk" @click="update">
          <Icon name="ArrowUp" :size="14" :stroke-width="2.2" />{{ updateLabel }}
        </button>
        <DropdownMenu>
          <DropdownMenuTrigger as-child>
            <button type="button" class="more-button" :title="t('publications.actions')" :aria-label="t('publications.actions')"><Icon name="Ellipsis" :size="16" /></button>
          </DropdownMenuTrigger>
          <DropdownMenuContent class="publication-actions-menu" align="end" :side-offset="6">
            <DropdownMenuItem @select="openPage"><Icon name="ExternalLink" :size="15" />{{ t('publications.openPage') }}</DropdownMenuItem>
            <DropdownMenuItem @select="openCollection"><Icon name="Folder" :size="15" />{{ t('publications.openCollection') }}</DropdownMenuItem>
            <template v-if="editable">
              <DropdownMenuSeparator />
              <DropdownMenuItem class="bad" @select="publications.askUnpublish(current.collectionId)"><Icon name="Link2Off" :size="15" />{{ t('publications.unpublish') }}</DropdownMenuItem>
            </template>
          </DropdownMenuContent>
        </DropdownMenu>
      </header>

      <Tabs :model-value="section" class="pubs-tabs" @update:model-value="section = $event as PublicationSection">
        <TabsList class="pubs-strip">
          <TabsTrigger v-for="item in sections" :key="item.key" :value="item.key">
            <TabText>
              {{ item.label }}
              <span v-if="item.count" class="reading-tab-count">{{ item.count }}</span>
            </TabText>
          </TabsTrigger>
        </TabsList>
      </Tabs>

      <div class="pubs-body">
        <Spinner v-if="opening || initializing" class="text-accent" />
        <!-- Kept mounted while a page reopens, so a refresh of the same page does not blink. -->
        <div v-show="!opening && !initializing" class="pubs-content">
          <PublicationSummary v-if="section === 'summary'" :url="current.url ?? ''" :locked="current.visibility === 'password'"
            :details="details.state.value" :period="publications.period" :notes="notes" :behind="behind"
            @period="pickPeriod" @copy="copy" @changes="section = 'changes'" @open="openRequest" />

          <section v-else-if="section === 'changes'" class="pane narrow">
            <div class="head">
              <span class="head-title">{{ t('publications.changes') }}</span>
              <span v-if="notes.length" class="head-warn">· {{ t('publications.notOnPage', { n: notes.length }) }}</span>
            </div>
            <PublicationChangeRows :notes="notes" />
            <div v-if="!notes.length && !behind" class="quiet ok">
              <Icon name="Check" :size="13" :stroke-width="2.6" class="mark-ok" />{{ t('publications.noChanges') }}
            </div>
            <div v-else-if="!notes.length" class="quiet">
              <Icon name="TriangleAlert" :size="13" :stroke-width="2.2" class="mark-warn" />{{ t('publications.changesPending') }}
            </div>
          </section>

          <section v-else-if="section === 'versions'" class="pane narrow">
            <div class="head">
              <span class="head-title" :title="t('publications.versionsHint')">{{ t('publications.versions') }}</span>
              <span v-if="versions.length">· {{ versions.length }}</span>
            </div>
            <Spinner v-if="details.loading.value && !details.state.value" class="text-accent" />
            <div v-for="version in versions" :key="version.revision" class="version">
              <span class="version-number">v{{ version.revision }}</span>
              <span class="version-text">{{ momentText(version.publishedAt) }}<span class="version-note"> · {{ versionNote(version) }}</span></span>
              <span v-if="version.revision === current.revision" class="version-current">{{ t('publications.onPage') }}</span>
              <button v-else-if="editable" type="button" class="link" :disabled="disabled" @click="restore(version.revision)">
                {{ t(restoring === version.revision ? 'publications.restoring' : 'publications.restore') }}
              </button>
            </div>
            <button v-if="!details.state.value && !details.loading.value" type="button" class="link retry" @click="readDetails">
              {{ t('publications.retryDetails') }}
            </button>
          </section>

          <section v-else-if="section === 'access'" class="pane slim">
            <div class="head"><span class="head-title">{{ t('publications.whoSees') }}</span></div>
            <PublicationFields part="visibility" :visibility="publications.visibility" :environment-ids="publications.environmentIds"
              :environments="publications.environments" :disabled="disabled"
              @visibility="publications.visibility = $event" @environment="publications.choose" />
            <PublicationPassword v-if="publications.visibility === 'password'" :key="current.collectionId" v-model="publications.password"
              class="password-row" save :disabled="disabled"
              :placeholder="t(current.visibility === 'password' ? 'publications.passwordUnavailable' : 'publications.newPassword')"
              :save-disabled="!publications.passwordChanged || !passwordFits(publications.password)" @save="update" />
            <span v-if="publications.password && !passwordOk" class="password-note">{{ t('publications.passwordLength', { min: PASSWORD.min, max: PASSWORD.max }) }}</span>
            <div class="head spaced"><span class="head-title">{{ t('publications.link') }}</span></div>
            <PublicationLink :url="current.url ?? ''" :locked="current.visibility === 'password'" @copy="copy" />
          </section>

          <section v-else class="pane slim">
            <div class="head"><span class="head-title">{{ t('publications.whatReaderSees') }}</span></div>
            <PublicationFields part="environment" :visibility="publications.visibility" :environment-ids="publications.environmentIds"
              :environments="publications.environments" :disabled="disabled"
              @visibility="publications.visibility = $event" @environment="publications.choose" />
            <PublicationOptions v-if="publications.options" :options="publications.options" :disabled="disabled" @choose="publications.chooseOption" />
          </section>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.pubs-page {
  @apply flex-1 min-h-0 flex flex-col;
  line-height: normal;
}

.pubs-head {
  @apply flex items-center flex-none;
  height: 3.75rem;
  padding: 0 1.5rem;
  gap: 0.875rem;
  box-sizing: border-box;
}

.pubs-head.lined {
  height: 4rem;
  border-bottom: 1px solid var(--border);
}

.pubs-title {
  @apply flex-none;
  font-size: 1.125rem;
  font-weight: 600;
  letter-spacing: -0.01em;
}

.pubs-meta {
  @apply flex-none whitespace-nowrap text-text-tertiary;
  font-size: var(--text-12);
}

.pubs-gap {
  flex: 1 1 0;
  min-width: 0;
}

.pending-link {
  @apply flex items-center flex-none whitespace-nowrap border-0 bg-transparent p-0 text-text cursor-default;
  gap: 0.4375rem;
  font: inherit;
}

.pending-dot {
  @apply flex-none rounded-full;
  width: 0.4375rem;
  height: 0.4375rem;
  background: var(--orange);
}

.open-page {
  @apply flex-none whitespace-nowrap border-0 bg-transparent text-text cursor-pointer;
  height: 2rem;
  padding: 0 0.75rem;
  border-radius: 0.5rem;
  box-shadow: inset 0 0 0 1px var(--border);
  font: inherit;
}

.open-page:hover {
  background: var(--bg-hover);
}

.update {
  @apply flex items-center flex-none whitespace-nowrap border-0 cursor-pointer;
  height: 2rem;
  padding: 0 0.875rem 0 0.6875rem;
  gap: 0.4375rem;
  border-radius: 0.5rem;
  background: var(--accent);
  color: var(--accent-text);
  font: inherit;
  font-weight: 600;
}

.update:hover:not(:disabled) {
  filter: brightness(1.06);
}

.more-button {
  @apply flex items-center justify-center flex-none border-0 bg-transparent text-text cursor-pointer;
  width: 2rem;
  height: 2rem;
  padding: 0;
  border-radius: 0.5rem;
}

.more-button:hover,
.more-button[data-state='open'] {
  background: var(--bg-hover);
}

.pubs-tabs {
  @apply flex flex-none;
  height: 2.125rem;
  padding: 0 1.5rem;
  border-bottom: 1px solid var(--border);
}

.pubs-strip {
  @apply flex-1 items-end min-w-0;
  gap: 1.25rem;
}

.pubs-strip :deep(.reading-tab) {
  padding: 0 0 0.5625rem;
}

.pubs-empty {
  @apply flex-1 min-h-0 overflow-auto;
  padding: 2rem 1.5rem;
}

.pubs-body {
  @apply flex-1 min-h-0 overflow-auto;
  padding: 1.25rem 1.5rem 1.5rem;
}

.pane {
  @apply flex flex-col min-w-0;
}

.pane.narrow {
  max-width: 47.5rem;
}

.pane.slim {
  max-width: 32.5rem;
}

.pane :deep(.publication-field) {
  height: 2.25rem;
}

.head {
  @apply flex items-baseline text-text-tertiary;
  height: 1.75rem;
  gap: 0.375rem;
  font-size: var(--text-12);
}

.head.spaced {
  height: auto;
  padding-top: 0.875rem;
  line-height: 1.75rem;
}

.head-title {
  @apply text-text-secondary;
  font-weight: 600;
}

.head-warn {
  @apply text-orange;
}

.quiet {
  @apply flex items-center text-text-tertiary;
  height: 2.125rem;
  gap: 0.5rem;
}

.quiet.ok {
  @apply text-text-secondary;
}

.mark-ok {
  @apply flex-none text-green;
}

.mark-warn {
  @apply flex-none text-orange;
}

.version {
  @apply flex items-baseline;
  height: 2.125rem;
  line-height: 2.125rem;
  margin: 0 -0.625rem;
  padding: 0 0.625rem;
  gap: 0.75rem;
  border-radius: 0.5rem;
}

.version:hover {
  background: var(--bg-hover);
}

.version-number {
  @apply flex-none text-text-secondary;
  width: 1.625rem;
  font-family: var(--mono);
  font-size: var(--text-12);
  font-weight: 600;
}

.version-text {
  @apply flex-1 min-w-0 truncate;
}

.version-note {
  @apply text-text-tertiary;
}

.version-current {
  @apply flex-none text-text-tertiary;
  font-size: var(--text-13);
}

.link {
  @apply flex-none border-0 bg-transparent p-0 cursor-pointer whitespace-nowrap text-accent;
  font: inherit;
  font-size: var(--text-13);
}

.link.retry {
  align-self: flex-start;
  margin-top: 0.5rem;
}

.password-row {
  padding: 0 0 0.5rem;
}

.password-note {
  @apply text-red text-12;
}

button:disabled {
  @apply cursor-default opacity-45;
}

:global(.menu.publication-actions-menu) {
  width: 196px;
  min-width: 176px;
  padding: 0.3125rem;
  border-radius: 0.625rem;
}

:global(.publication-actions-menu .menu-item) {
  height: 2rem;
  padding: 0 0.625rem;
  gap: 0.625rem;
  border-radius: 0.4375rem;
}

:global(.publication-actions-menu .menu-item svg) {
  color: var(--text-secondary);
  flex: none;
}

:global(.publication-actions-menu .menu-item.bad),
:global(.publication-actions-menu .menu-item.bad svg) {
  color: var(--red);
}

:global(.publication-actions-menu .menu-item.bad:hover),
:global(.publication-actions-menu .menu-item.bad[data-highlighted]) {
  background: var(--red-soft);
}
</style>
