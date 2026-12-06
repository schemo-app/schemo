<script setup lang="ts">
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
import PublicationChanges from './PublicationChanges.vue'
import PublicationVersions from './PublicationVersions.vue'
import PublicationHead from './PublicationHead.vue'
import PublicationLink from './PublicationLink.vue'
import PublicationFields from './PublicationFields.vue'
import PublicationOptions from './PublicationOptions.vue'
import PublicationPassword from './PublicationPassword.vue'
import PublicationSkeleton from './PublicationSkeleton.vue'
import type { PublicationSection } from '../../stores/publications'
import { usePublicationPage } from '../../composables/usePublicationPage'
import { passwordFits } from '../../lib/publicationText'
import { PASSWORD } from '../../lib/layout'
import { t } from '../../i18n'

const {
  publications, details, restoring, initializing, opening, selected, section,
  live, current, rows, behind, notes, editable, disabled, passwordOk, pending, versions, sections, meta, updateLabel,
  readDetails, restore, pickPeriod, openPage, copy, openCollection, openRequest, update,
} = usePublicationPage()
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
          <Icon name="ArrowUp" :size="14" />{{ updateLabel }}
        </button>
        <DropdownMenu>
          <DropdownMenuTrigger as-child>
            <button type="button" class="more-button" :title="t('publications.actions')" :aria-label="t('publications.actions')"><Icon name="Ellipsis" :size="16" /></button>
          </DropdownMenuTrigger>
          <DropdownMenuContent class="publication-actions-menu" align="end" :side-offset="6">
            <DropdownMenuItem @select="openPage"><Icon name="ExternalLink" :size="14" />{{ t('publications.openPage') }}</DropdownMenuItem>
            <DropdownMenuItem @select="openCollection"><Icon name="Folder" :size="14" />{{ t('publications.openCollection') }}</DropdownMenuItem>
            <template v-if="editable">
              <DropdownMenuSeparator />
              <DropdownMenuItem class="bad" @select="publications.askUnpublish(current.collectionId)"><Icon name="Link2Off" :size="14" />{{ t('publications.unpublish') }}</DropdownMenuItem>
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
        <PublicationSkeleton v-if="opening || initializing" :summary="section === 'summary'" />
        <!-- Kept mounted while a page reopens, so a refresh of the same page does not blink. -->
        <div v-show="!opening && !initializing" class="pubs-content">
          <PublicationSummary v-if="section === 'summary'" :url="current.url ?? ''" :locked="current.visibility === 'password'"
            :details="details.state.value" :period="publications.period" :notes="notes" :behind="behind"
            @period="pickPeriod" @copy="copy" @changes="section = 'changes'" @open="openRequest" />

          <PublicationChanges v-else-if="section === 'changes'" :notes="notes" :behind="behind" />

          <PublicationVersions v-else-if="section === 'versions'" :versions="versions" :revision="current.revision"
            :loaded="!!details.state.value" :loading="details.loading.value" :editable="editable" :disabled="disabled"
            :restoring="restoring" @restore="restore" @retry="readDetails" />

          <section v-else-if="section === 'access'" class="pane slim">
            <PublicationHead :title="t('publications.whoSees')" />
            <PublicationFields part="visibility" :visibility="publications.visibility" :environment-ids="publications.environmentIds"
              :environments="publications.environments" :disabled="disabled"
              @visibility="publications.visibility = $event" @environment="publications.choose" />
            <PublicationPassword v-if="publications.visibility === 'password'" :key="current.collectionId" v-model="publications.password"
              class="password-row" save :disabled="disabled"
              :placeholder="t(current.visibility === 'password' ? 'publications.passwordUnavailable' : 'publications.newPassword')"
              :save-disabled="!publications.passwordChanged || !passwordFits(publications.password)" @save="update" />
            <span v-if="publications.password && !passwordOk" class="password-note">{{ t('publications.passwordLength', { min: PASSWORD.min, max: PASSWORD.max }) }}</span>
            <PublicationHead :title="t('publications.link')" spaced />
            <PublicationLink :url="current.url ?? ''" :locked="current.visibility === 'password'" @copy="copy" />
          </section>

          <section v-else class="pane slim">
            <PublicationHead :title="t('publications.whatReaderSees')" />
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

.pane.slim {
  max-width: 32.5rem;
}

.pane :deep(.publication-field) {
  height: 2.25rem;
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
  border-radius: 0.75rem;
}

:global(.publication-actions-menu .menu-item) {
  height: 2rem;
  padding: 0 0.625rem;
  gap: 0.625rem;
  border-radius: 0.5rem;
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
