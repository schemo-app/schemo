<script setup lang="ts">
import { computed } from 'vue'
import type { RecordView } from '../../lib/requestRecord'
import { formatMicros, t } from '../../i18n'
import { splitAddress } from '../../lib/address'

const { record } = defineProps<{ record: RecordView }>()

interface Phase {
  label: string
  us: number
  // Where the phase starts and how much of the whole it takes, both read off the bars above it: the
  // request is drawn as a waterfall, so a phase after a slow one is drawn after it.
  offset: number
}

// An absent phase did not happen (a reused connection dials nothing); a zero means it was measured.
const phases = computed<Phase[]>(() => {
  const all = [
    { label: t('response.timings.dns'), us: record.dnsUs },
    { label: t('response.timings.connect'), us: record.connectUs },
    { label: t('response.timings.tls'), us: record.tlsUs },
    { label: t('response.timings.wait'), us: record.waitUs },
    { label: t('response.timings.download'), us: record.downloadUs },
  ]
  let at = 0
  return all
    .filter((phase) => phase.us != null)
    .map((phase) => {
      const offset = at
      at += phase.us ?? 0
      return { label: phase.label, us: phase.us ?? 0, offset }
    })
})

const totalUs = computed(() => Math.max(1, record.durationUs))

// A bar is placed where the phases before it ended, so the track reads as one request rather than as
// five bars of their own.
function place(phase: Phase): Record<string, string> {
  return {
    left: `${Math.min(100, (phase.offset / totalUs.value) * 100)}%`,
    width: `${Math.min(100, (phase.us / totalUs.value) * 100)}%`,
  }
}

// A fresh connection always has a connect phase and a reused one never does.
const reusedConnection = computed(
  () =>
    record.connectUs == null &&
    record.source === 'manual' &&
    (record.waitUs != null || record.downloadUs != null)
)

const connectionNote = computed(() => {
  if (phases.value.length === 0) return t('response.timings.unmeasured')
  if (reusedConnection.value) return t('response.timings.reused')
  if (record.connectUs == null) return ''
  return t('response.timings.fresh', { host: splitAddress(record.url).host })
})
</script>

<template>
  <div class="timings">
    <!-- The total stands in the answer's row above. -->
    <div v-if="phases.length" class="bars">
      <div v-for="p in phases" :key="p.label" class="timing-row">
        <span class="timing-label">{{ p.label }}</span>
        <div class="timing-track">
          <div class="timing-fill" :style="place(p)"></div>
        </div>
        <span class="timing-value">{{ formatMicros(p.us) }}</span>
      </div>
    </div>
    <span v-if="connectionNote" class="timing-foot">{{ connectionNote }}</span>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.timings {
  @apply min-h-full flex flex-col bg-bg;
  padding: 1.125rem 1.5rem 1.5rem;
  gap: 1.125rem;
  max-width: 47.5rem;
}

.bars {
  @apply flex flex-col;
  gap: 0.75rem;
}

.timing-row {
  @apply grid items-center;
  grid-template-columns: 10.625rem minmax(0, 1fr) 4.375rem;
  gap: 0.875rem;
}

.timing-label {
  @apply text-13 text-text-secondary;
}

.timing-track {
  @apply relative;
  height: 0.625rem;
  border-radius: 0.3125rem;
  background: var(--chip);
}

.timing-fill {
  @apply absolute;
  top: 0;
  bottom: 0;
  min-width: 3px;
  border-radius: 0.3125rem;
  background: var(--accent);
}

.timing-value {
  @apply text-end text-text;
  font-family: var(--mono);
  font-size: var(--text-13);
  font-variant-numeric: tabular-nums;
}

.timing-foot {
  @apply text-text-tertiary;
  font-size: var(--text-12);
}
</style>
