<script setup lang="ts">
import { computed } from 'vue'
import { t } from '../../i18n'
import { metaLine } from '../../lib/format'
import { useCaptureStore } from '../../stores/capture'
import { useRecordsStore } from '../../stores/records'
import { useHarExport } from '../../composables/useHarExport'
import { useHistorySession } from '../../composables/useHistorySession'

// The live line over the history while the browser records: what is being recorded, the pause
// for it, and the export of what it caught. Narrowed to one tab, it speaks of that tab alone.
const records = useRecordsStore()
const capture = useCaptureStore()
const { group: sessionGroup, title: sessionTitle, tab: sessionTab } = useHistorySession()
const { exportHar } = useHarExport(() => records.sessionFilter)

const recording = computed(() => (sessionTab.value ? !sessionTab.value.paused : capture.recording))
const shown = computed(() => capture.connected && (records.sessionFilter ? !!sessionTab.value : capture.recording))

const action = computed(() => {
  if (!records.sessionFilter) return t('capture.pauseAll')
  return recording.value ? t('history.pause') : t('history.resume')
})

const line = computed(() => {
  const parts: string[] = []
  if (sessionGroup.value) parts.push(sessionTitle.value)
  if (capture.browser) parts.push(capture.browser)
  if (records.sessionFilter) {
    parts.push(t('history.requestsN', { n: sessionGroup.value?.items.length ?? 0 }))
  } else {
    parts.push(t('capture.recordingTabs', {
      active: capture.tabList.filter((tab) => !tab.paused).length,
      total: capture.tabList.length,
    }))
  }
  return metaLine(...parts)
})
</script>

<template>
  <div v-if="shown" class="hist-rec" :class="{ paused: !recording }">
    <span class="hist-rec-dot"></span>
    <span class="hist-rec-title">{{ recording ? t('history.recording') : t('history.paused') }}</span>
    <span class="hist-rec-line">{{ line }}</span>
    <button type="button" class="hist-rec-btn" @click="capture.toggle(records.sessionFilter || undefined)">
      {{ action }}
    </button>
    <button type="button" class="hist-rec-btn" @click="exportHar()">
      {{ t('files.exportHar') }}
    </button>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.hist-rec {
  @apply flex items-center flex-none;
  margin: 0 1.25rem;
  height: 2.875rem;
  gap: 0.75rem;
  padding: 0 0.5rem 0 0.875rem;
  border-radius: 0.625rem;
  background: var(--raise);
  box-shadow: inset 0 0 0 1px var(--border);
}

.hist-rec-dot {
  @apply flex-none;
  width: 0.5rem;
  height: 0.5rem;
  border-radius: 999px;
  background: var(--red);
  box-shadow: 0 0 0 0.1875rem var(--red-soft);
}

.hist-rec.paused .hist-rec-dot {
  background: var(--text-tertiary);
  box-shadow: none;
}

.hist-rec-title {
  @apply flex-none font-semibold;
}

.hist-rec-line {
  @apply flex-1 min-w-0 fade-end text-text-secondary;
}

.hist-rec-btn {
  @apply flex-none;
  height: 2rem;
  padding: 0 0.75rem;
  border: 0;
  border-radius: 0.5rem;
  background: var(--bg-panel);
  color: var(--text);
  font: inherit;
  cursor: default;
  box-shadow: 0 0 0 1px var(--border);
}

.hist-rec-btn:hover {
  background: var(--bg-hover);
}
</style>
