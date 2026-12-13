<script setup lang="ts">
import { computed } from 'vue'
import ChangeSign from '../ui/ChangeSign.vue'
import Icon from '../ui/Icon.vue'
import PublicationViews from './PublicationViews.vue'
import type { ActivityPeriod, PublicationDetails } from '../../../bindings/schemo/internal/domain'
import { pageAddress, visibilityLabel, type ChangeNote } from '../../lib/publicationText'
import { eventsOf } from '../../lib/publicationStats'
import { methodInkClass } from '../../lib/format'
import { formatNumber, t } from '../../i18n'

// A page at a glance: what it is missing and what happened to it, and beside that its address and
// how it is read.
const { url, visibility, revision, details, period, notes, behind } = defineProps<{
  url: string
  visibility?: string
  revision: number
  details: PublicationDetails | null
  period: ActivityPeriod
  notes: ChangeNote[]
  behind: boolean
}>()
const emit = defineEmits<{
  period: [value: ActivityPeriod]
  copy: []
  page: []
  changes: []
  open: [requestId: string]
}>()

// The summary lists a few waiting changes; the changes tab has every one.
const CHANGES_SHOWN = 4

const top = computed(() => details?.activity?.top ?? [])
const events = computed(() => eventsOf(details?.versions, details?.imports ?? 0))

// The page can fall behind in ways a request list cannot show.
const headline = computed(() => {
  if (notes.length) return t('publications.changesWait', notes.length)
  return t(behind ? 'publications.changesPending' : 'publications.noChanges')
})
const standing = computed(() => {
  if (notes.length) return t('publications.afterUpdate', { n: revision })
  return t(behind ? 'publications.showsVersion' : 'publications.upToDate', { n: revision })
})
</script>

<template>
  <div class="summary">
    <div class="main">
      <h2 class="headline">
        <Icon v-if="!behind" name="Check" :size="14" class="mark-ok" />{{ headline }}
      </h2>
      <p class="standing">{{ standing }}</p>
      <div v-for="(note, at) in notes.slice(0, CHANGES_SHOWN)" :key="at" class="change">
        <ChangeSign :sign="note.sign" :tone="note.tone" class="change-sign" />
        <span v-if="note.method" class="change-method" :class="methodInkClass(note.method)">{{ note.method }}</span>
        <span class="change-text">
          <span class="change-name">{{ note.name }}</span>
          <span class="change-detail">{{ note.detail }}</span>
        </span>
      </div>
      <div v-if="notes.length > CHANGES_SHOWN" class="more">
        <button type="button" class="link" @click="emit('changes')">{{ t('publications.allChanges') }} · {{ notes.length }}</button>
      </div>

      <h3 class="title events">{{ t('publications.events') }}</h3>
      <div v-for="(event, at) in events" :key="at" class="event">
        <span class="event-when">{{ event.when }}</span>
        <span class="event-text" data-fit-title>{{ event.text }}<span class="event-note"> · {{ event.note }}</span></span>
      </div>
    </div>

    <aside class="rail">
      <h3 class="title">{{ t('publications.page') }}</h3>
      <div class="fact">
        <button type="button" class="url" :title="t('publications.openPage')" @click="emit('page')">{{ pageAddress(url) }}</button>
        <button type="button" class="copy" :title="t('publications.copyLink')" :aria-label="t('publications.copyLink')" @click="emit('copy')">
          <Icon name="Copy" :size="12" />
        </button>
      </div>
      <div class="fact">
        <span class="fact-name">{{ t('publications.visibility') }}</span>
        <span class="access">
          <Icon v-if="visibility === 'password'" name="Lock" :size="12" class="lock" />{{ visibilityLabel(visibility) }}
        </span>
      </div>

      <PublicationViews :activity="details?.activity ?? null" :period @period="emit('period', $event)" />

      <h3 class="title opened">{{ t('publications.mostOpened') }}</h3>
      <button v-for="row in top" :key="row.requestId || row.name" type="button" class="top" :disabled="!row.requestId"
        @click="row.requestId && emit('open', row.requestId)">
        <span class="top-method" :class="methodInkClass(row.method)">{{ row.method }}</span>
        <span class="top-name" data-fit-title>{{ row.name }}</span>
        <span class="top-n">{{ formatNumber(row.opens) }}</span>
      </button>
      <p v-if="!top.length" class="quiet">{{ t('publications.noneOpened') }}</p>
    </aside>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.summary {
  @apply flex flex-1;
}

.main {
  @apply flex flex-1 flex-col min-w-0;
  padding: 1.375rem 2rem 2rem 1.5rem;
}

.rail {
  @apply flex flex-none flex-col;
  width: 18.75rem;
  padding: 1.375rem 1.5rem 2rem 1.25rem;
  border-inline-start: 1px solid var(--border);
}

@container publication (max-width: 42.5rem) {
  .summary {
    @apply flex-col;
  }

  .main {
    flex: none;
    padding-inline-end: 1.5rem;
  }

  .rail {
    width: auto;
    padding-inline-start: 1.5rem;
    border-inline-start: 0;
    border-top: 1px solid var(--border);
  }
}

.headline {
  @apply m-0 flex items-center text-16 font-semibold;
  gap: 0.5rem;
}

.mark-ok {
  @apply flex-none text-green;
}

.standing {
  @apply m-0 text-text-tertiary;
  padding: 0.25rem 0 0.875rem;
}

.change {
  @apply flex items-start;
  gap: 0.625rem;
  padding: 0.6875rem 0;
  border-top: 1px solid var(--line2);
}

.change-sign {
  margin-top: 1px;
}

.change-method {
  @apply flex-none;
  width: 3.25rem;
  font-family: var(--mono);
  font-size: var(--text-12);
  font-weight: 550;
  line-height: 1.125rem;
}

.change-text {
  @apply flex flex-1 flex-col min-w-0;
  gap: 0.1875rem;
}

.change-name {
  @apply truncate font-medium;
}

.change-detail {
  @apply text-12 text-text-tertiary;
  text-wrap: pretty;
}

.more {
  padding: 0.625rem 0;
  border-top: 1px solid var(--line2);
}

.link {
  @apply border-0 bg-transparent p-0 cursor-pointer text-accent;
  font: inherit;
}

.link:hover {
  text-decoration: underline;
}

.title {
  @apply m-0 text-12 font-semibold text-text-tertiary;
  padding-bottom: 0.375rem;
}

.title.events {
  padding-top: 2rem;
}

.title.opened {
  padding-top: 1.75rem;
}

.event {
  @apply flex items-baseline;
  height: 2.125rem;
  line-height: 2.125rem;
  gap: 0.625rem;
  border-top: 1px solid var(--line2);
}

.event-when {
  @apply flex-none truncate text-12 text-text-tertiary;
  width: 7.5rem;
}

.event-text {
  @apply flex-1 min-w-0 truncate;
}

.event-note {
  @apply text-text-tertiary;
}

.fact {
  @apply flex items-center justify-between min-w-0;
  height: 2rem;
  gap: 0.25rem;
  border-top: 1px solid var(--line2);
}

.fact-name {
  @apply text-text-tertiary;
}

.url {
  @apply flex-1 min-w-0 truncate border-0 bg-transparent p-0 text-start text-text cursor-pointer;
  font-family: var(--mono);
  font-size: var(--text-12);
  line-height: 1.5rem;
}

.url:hover {
  @apply text-accent;
}

.copy {
  @apply flex flex-none items-center justify-center border-0 bg-transparent p-0 text-text-tertiary cursor-pointer;
  width: 1.5rem;
  height: 1.5rem;
  border-radius: 0.375rem;
}

.copy:hover {
  @apply bg-bg-hover text-text;
}

.access {
  @apply flex items-center;
  gap: 0.375rem;
}

.lock {
  @apply flex-none text-text-tertiary;
}

.top {
  @apply flex items-center border-0 bg-transparent p-0 text-start text-text cursor-default;
  height: 1.875rem;
  gap: 0.5rem;
  border-top: 1px solid var(--line2);
  font: inherit;
}

.top:hover:not(:disabled) {
  @apply text-accent;
}

.top-method {
  @apply flex-none;
  width: 3rem;
  font-family: var(--mono);
  font-size: var(--text-12);
  font-weight: 550;
}

.top-name {
  @apply flex-1 min-w-0 truncate;
}

.top-n {
  @apply flex-none text-12 text-text-secondary;
  font-variant-numeric: tabular-nums;
}

.quiet {
  @apply m-0 text-text-tertiary;
  padding: 0.375rem 0;
}
</style>
