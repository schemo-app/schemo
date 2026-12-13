<script setup lang="ts">
import { computed } from 'vue'
import { DropdownMenuRoot as DropdownMenu, DropdownMenuTrigger } from 'reka-ui'
import { t } from '../../i18n'
import { groupLabel } from '../../lib/recordTabs'
import { useCaptureStore } from '../../stores/capture'
import { useRecordsStore } from '../../stores/records'
import { useCaptureStatus } from '../../composables/useCaptureStatus'
import { useHarExport } from '../../composables/useHarExport'
import Button from '../ui/Button.vue'
import DropdownMenuContent from '../ui/DropdownMenuContent.vue'
import DropdownMenuItem from '../ui/DropdownMenuItem.vue'
import Icon from '../ui/Icon.vue'
import CaptureStatus from './CaptureStatus.vue'
import TabFavicon from './TabFavicon.vue'

// The capture page's two bars: the search and quick filters with the recording controls, and the
// browser tabs to narrow the list to. `selected` is the tab key the list shows, empty for all.
const { errorCount, slowCount, count } = defineProps<{
  errorCount: number
  slowCount: number
  count: number
}>()

const selected = defineModel<string>('selected', { required: true })
const query = defineModel<string>('query', { required: true })
const errorsOnly = defineModel<boolean>('errorsOnly', { required: true })
const slowOnly = defineModel<boolean>('slowOnly', { required: true })

const records = useRecordsStore()
const capture = useCaptureStore()
const { openTabs, liveTabs, recording, status } = useCaptureStatus()
const { exportHar } = useHarExport(() => selected.value)

const sessions = computed(() => capture.sessions)
const selectedSession = computed(() => sessions.value.find((session) => session.key === selected.value))
const canToggleSelected = computed(() => !!selectedSession.value?.tab)

const selectedAction = computed(() => {
  const session = selectedSession.value
  if (!session?.tab) return t('capture.selectedOnly')
  return session.tab.paused ? t('capture.resumeSelected') : t('capture.pauseSelected')
})

const selectedNote = computed(() => {
  const session = selectedSession.value
  if (!session) return t('capture.selectTabHint')
  if (!session.tab) return t('capture.ended')
  return groupLabel(session)
})

function pick(key: string) {
  selected.value = selected.value === key ? '' : key
}

function showHistory() {
  records.openSession(selected.value)
}

function toggleSelected() {
  if (canToggleSelected.value) void capture.toggle(selected.value)
}
</script>

<template>
  <div class="cap-head">
    <div class="cap-filters">
      <label class="cap-search">
        <Icon name="Search" :size="12" />
        <input v-model="query" :aria-label="t('common.search')" :placeholder="t('history.filterPlaceholder')" spellcheck="false" autocorrect="off" autocapitalize="off" />
      </label>
      <button type="button" class="cap-chip cap-quick" :class="{ selected: errorsOnly, quiet: !errorCount && !errorsOnly }" :aria-pressed="errorsOnly" @click="errorsOnly = !errorsOnly">
        <span class="cap-dot error"></span>{{ t('history.errors') }} <span class="text-text-tertiary">{{ errorCount }}</span>
      </button>
      <button type="button" class="cap-chip cap-quick" :class="{ selected: slowOnly, quiet: !slowCount && !slowOnly }" :aria-pressed="slowOnly" @click="slowOnly = !slowOnly">
        <span class="cap-dot slow"></span>{{ t('history.slow') }} <span class="text-text-tertiary">{{ slowCount }}</span>
      </button>
    </div>
    <div class="cap-actions">
      <CaptureStatus v-if="!capture.connected" :text="status" />
      <span class="cap-count" :title="status">{{ t('history.requestsN', { n: count }) }}</span>
      <button type="button" class="cap-history" :title="t('capture.showHistory')" :aria-label="t('capture.showHistory')" @click="showHistory">
        <Icon name="History" :size="16" />
      </button>
      <Button
        size="field"
        :disabled="!records.browserRecords.length"
        @click="exportHar()"
      >
        {{ t('files.exportHar') }}
      </Button>
      <div class="cap-control" :class="{ paused: capture.connected && !recording }">
        <button
          type="button"
          class="cap-toggle"
          :disabled="!capture.connected || !openTabs.length"
          :title="t('capture.allTabsHint')"
          :aria-label="recording ? t('capture.pauseAll') : t('capture.resumeAll')"
          @click="capture.toggle()"
        >
          <Icon v-if="recording" name="Pause" :size="12" />
          <span v-else class="record-dot"></span>
          <span class="truncate">{{ recording ? t('capture.pauseAll') : t('capture.resumeAll') }}</span>
        </button>
        <DropdownMenu>
          <DropdownMenuTrigger as-child>
            <button
              type="button"
              class="cap-toggle-menu"
              :disabled="!capture.connected"
              :title="t('capture.chooseTabs')"
              :aria-label="t('capture.chooseTabs')"
            >
              <Icon name="ChevronDown" :size="12" />
            </button>
          </DropdownMenuTrigger>
          <DropdownMenuContent class="cap-menu">
            <DropdownMenuItem class="cap-menu-item" :disabled="!openTabs.length" @select="capture.toggle()">
              <span>{{ recording ? t('capture.pauseAll') : t('capture.resumeAll') }}</span>
              <span class="cap-menu-note">
                {{ t('capture.openAndRecording', { total: openTabs.length, active: liveTabs.length }) }}
              </span>
            </DropdownMenuItem>
            <DropdownMenuItem class="cap-menu-item" :disabled="!canToggleSelected" @select="toggleSelected">
              <span>{{ selectedAction }}</span>
              <span class="cap-menu-note">{{ selectedNote }}</span>
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    </div>
  </div>
  <div class="cap-filter-bar">
    <div class="cap-chips">
      <button
        type="button"
        class="cap-chip"
        :class="{ selected: !selected }"
        :aria-pressed="!selected"
        @click="selected = ''"
      >
        {{ t('capture.allTabs') }}
      </button>
      <button
        v-for="session in sessions"
        :key="session.key"
        type="button"
        class="cap-chip cap-chip--tab"
        :class="{ selected: selected === session.key, ended: !session.tab }"
        :title="groupLabel(session)"
        :aria-pressed="selected === session.key"
        @click="pick(session.key)"
      >
        <TabFavicon :src="session.favIconUrl" :label="groupLabel(session)" :tab-key="session.key" />
        <span class="cap-chip-name">{{ groupLabel(session) }}</span>
        <span
          v-if="session.tab && !session.tab.paused && capture.connected"
          class="cap-dot live"
          :title="t('capture.recording')"
        ></span>
        <span v-else class="cap-chip-state">{{ session.tab ? t('capture.tabPaused') : t('capture.ended') }}</span>
      </button>
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.cap-dot {
  @apply status-dot;
  background: var(--text-tertiary);
}

.cap-head {
  @apply items-center flex-none;
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  min-height: 3.5rem;
  gap: 0.625rem;
  padding: 0.5rem 1.25rem;
}

.cap-filters,
.cap-actions {
  @apply flex items-center min-w-0 flex-wrap;
  gap: 0.625rem;
}

.cap-actions {
  justify-content: flex-end;
}

@container (max-width: 48rem) {
  .cap-head {
    grid-template-columns: minmax(0, 1fr);
  }
}

.cap-search {
  @apply flex items-center min-w-0 text-text-tertiary;
  flex: 0 1 17.5rem;
  min-width: 8.75rem;
  gap: 0.4375rem;
  height: 1.875rem;
  padding: 0 0.625rem;
  border-radius: 0.4375rem;
  box-shadow: inset 0 0 0 1px var(--border);
}

.cap-search input {
  @apply flex-1 min-w-0 border-0 bg-transparent text-text;
  font: inherit;
  outline: none;
}

.cap-search:focus-within {
  box-shadow: inset 0 0 0 1px var(--accent);
}

.cap-count {
  @apply text-12 text-text-tertiary tabular-nums whitespace-nowrap;
}

.cap-history {
  @apply inline-grid place-items-center border-0 bg-transparent text-text-secondary cursor-pointer rounded-md;
  width: 1.75rem;
  height: 1.75rem;
}

.cap-history:hover {
  background: var(--bg-hover);
}

.cap-dot.slow {
  background: var(--warn-dot);
}

.cap-quick.quiet {
  opacity: 0.5;
}

.cap-dot.live,
.cap-dot.error,
.record-dot {
  background: var(--red);
}

.cap-control {
  @apply flex min-w-0;
  border-radius: 0.5rem;
  background: var(--chip);
  color: var(--text);
}

.cap-control.paused {
  background: var(--red-soft);
  color: var(--red-text);
}

.cap-toggle,
.cap-toggle-menu {
  @apply flex items-center justify-center cursor-pointer border-none bg-transparent text-inherit;
  height: 2rem;
  font-weight: 500;
}

.cap-toggle {
  min-width: 0;
  gap: 0.5rem;
  padding: 0 0.75rem;
  border-radius: 0.5rem 0 0 0.5rem;
}

.cap-toggle-menu {
  flex: none;
  width: 1.75rem;
  padding: 0;
  border-radius: 0 0.5rem 0.5rem 0;
  box-shadow: inset 1px 0 0 var(--border);
}

.cap-toggle:disabled,
.cap-toggle-menu:disabled {
  @apply opacity-45 cursor-default;
}

.cap-toggle:hover:not(:disabled),
.cap-toggle-menu:hover:not(:disabled) {
  background: var(--bg-hover);
}

.record-dot {
  @apply rounded-full;
  width: 0.5625rem;
  height: 0.5625rem;
}

.cap-menu {
  width: 18.75rem;
}

.cap-menu-item {
  @apply flex flex-col items-start;
  gap: 0.125rem;
  padding: 0.5rem 0.625rem;
}

.cap-menu-item[data-disabled] {
  @apply opacity-45 cursor-default;
}

.cap-menu-note {
  @apply text-12 text-text-tertiary truncate max-w-full;
}

.cap-filter-bar {
  @apply flex items-start flex-none;
  padding: 0 1.25rem 0.625rem;
}

.cap-chips {
  @apply flex flex-1 min-w-0 overflow-x-auto;
  scrollbar-width: none;
  gap: 0.375rem;
}

.cap-chip {
  @apply inline-flex items-center flex-none bg-transparent text-text border-none cursor-pointer;
  height: 1.75rem;
  max-width: 15.625rem;
  gap: 0.4375rem;
  padding: 0 0.75rem;
  border-radius: 0.875rem;
  box-shadow: inset 0 0 0 1px var(--border);
}

.cap-chip--tab {
  padding-inline-start: 0.3125rem;
}

.cap-chip:hover,
.cap-chip.selected {
  background: var(--bg-hover);
}

.cap-chip.selected {
  box-shadow: inset 0 0 0 1px var(--text-tertiary);
}

.cap-chip.ended {
  opacity: 0.6;
}

.cap-chip-name {
  @apply truncate min-w-0;
}

.cap-chip-state {
  @apply flex-none text-12 text-text-tertiary;
}
</style>
