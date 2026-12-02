<script setup lang="ts">
import { computed } from 'vue'
import Icon from '../ui/Icon.vue'
import PublicationLink from './PublicationLink.vue'
import PublicationViews from './PublicationViews.vue'
import PublicationChangeRows from './PublicationChangeRows.vue'
import type { ActivityPeriod, PublicationDetails } from '../../../bindings/schemo/internal/domain'
import type { ChangeNote } from '../../lib/publicationText'
import { eventsOf, topOf } from '../../lib/publicationStats'
import { methodInkClass } from '../../lib/format'
import { formatNumber, t } from '../../i18n'

// A page at a glance: its address, how it is read, what it is missing and what happened to it.
const props = defineProps<{
  url: string
  locked: boolean
  details: PublicationDetails | null
  period: ActivityPeriod
  notes: ChangeNote[]
  behind: boolean
}>()
const emit = defineEmits<{ period: [value: ActivityPeriod]; copy: []; changes: []; open: [requestId: string] }>()

// The summary lists a few waiting changes; the changes tab has every one.
const WAITING_SHOWN = 4

const top = computed(() => topOf(props.details?.activity?.top))
const waiting = computed(() => props.notes.slice(0, WAITING_SHOWN))
const events = computed(() => eventsOf(props.details?.versions, props.details?.imports ?? 0))
</script>

<template>
  <div class="summary">
    <PublicationLink :url="props.url" :locked="props.locked" @copy="emit('copy')" />
    <div class="grid">
      <PublicationViews :activity="props.details?.activity ?? null" :period="props.period" @period="emit('period', $event)" />

      <section class="block">
        <div class="head"><span class="head-title">{{ t('publications.mostOpened') }}</span></div>
        <button v-for="row in top" :key="row.requestId || row.name" type="button" class="top" :disabled="!row.requestId"
          @click="row.requestId && emit('open', row.requestId)">
          <span class="top-method" :class="methodInkClass(row.method)">{{ row.method }}</span>
          <span class="top-name">{{ row.name }}</span>
          <span class="top-track"><span class="top-fill" :style="{ width: row.share }"></span></span>
          <span class="top-n">{{ formatNumber(row.opens) }}</span>
        </button>
        <div v-if="!top.length" class="quiet">{{ t('publications.noneOpened') }}</div>
      </section>

      <section class="block">
        <div class="head">
          <span class="head-title">{{ t('publications.waiting') }}</span>
          <span>· {{ props.notes.length }}</span>
          <span class="head-gap"></span>
          <button v-if="props.notes.length" type="button" class="link" @click="emit('changes')">{{ t('publications.allChanges') }}</button>
        </div>
        <PublicationChangeRows :notes="waiting" />
        <div v-if="!props.notes.length && !props.behind" class="quiet ok">
          <Icon name="Check" :size="13" :stroke-width="2.6" class="mark-ok" />{{ t('publications.noChanges') }}
        </div>
        <div v-else-if="!props.notes.length" class="quiet">
          <Icon name="TriangleAlert" :size="13" :stroke-width="2.2" class="mark-warn" />{{ t('publications.changesPending') }}
        </div>
      </section>

      <section class="block">
        <div class="head"><span class="head-title">{{ t('publications.events') }}</span></div>
        <div v-for="(event, at) in events" :key="at" class="event">
          <span class="event-when">{{ event.when }}</span>
          <span class="event-text">{{ event.text }}<span class="event-note"> · {{ event.note }}</span></span>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.summary {
  @apply flex flex-col;
  gap: 1.25rem;
}

/* Two columns at most, however wide the window: four blocks in one row would squeeze the chart. */
.grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, max(340px, calc(50% - 1.25rem))), 1fr));
  gap: 1.5rem 2.5rem;
  align-items: start;
}

.block {
  @apply flex flex-col min-w-0;
}

.head {
  @apply flex items-baseline text-text-tertiary;
  height: 1.75rem;
  gap: 0.375rem;
  font-size: var(--text-12);
}

.head-title {
  @apply text-text-secondary;
  font-weight: 600;
}

.head-gap {
  @apply flex-1;
}

.link {
  @apply border-0 bg-transparent p-0 cursor-pointer text-accent;
  font: inherit;
  font-size: var(--text-13);
}

.top {
  @apply flex items-baseline border-0 bg-transparent text-left text-text cursor-default;
  /* The shorthand resets line-height, so it comes before it. */
  font: inherit;
  height: 2rem;
  line-height: 2rem;
  margin: 0 -0.625rem;
  padding: 0 0.625rem;
  gap: 0.625rem;
  border-radius: 0.5rem;
}

.top:hover:not(:disabled) {
  background: var(--bg-hover);
}

.top-method {
  @apply flex-none;
  width: 3.25rem;
  font-family: var(--mono);
  font-size: var(--text-12);
  font-weight: 700;
}

.top-name {
  @apply flex-1 min-w-0 truncate;
}

.top-track {
  @apply flex-none overflow-hidden;
  align-self: center;
  width: 5.625rem;
  height: 0.25rem;
  border-radius: 2px;
  background: var(--chip);
}

.top-fill {
  @apply block h-full;
  border-radius: 2px;
  background: var(--text-tertiary);
  opacity: 0.55;
}

.top-n {
  @apply flex-none text-right text-text-secondary;
  width: 2.125rem;
  font-size: var(--text-12);
  font-variant-numeric: tabular-nums;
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

.event {
  @apply flex items-baseline;
  min-height: 2rem;
  line-height: 2rem;
  gap: 0.625rem;
}

.event-when {
  @apply flex-none truncate text-text-tertiary;
  width: 6rem;
  font-size: var(--text-12);
  white-space: nowrap;
}

.event-text {
  @apply flex-1 min-w-0 truncate;
}

.event-note {
  @apply text-text-tertiary;
}
</style>
