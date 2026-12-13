<script setup lang="ts">
import { ref } from 'vue'
import { TabKind } from '../../../bindings/schemo/internal/domain'
import { WELCOME_STEPS } from '../../lib/welcomeCards'
import { useGettingStarted } from '../../composables/useGettingStarted'
import { t } from '../../i18n'
import { useEnvironmentsStore } from '../../stores/environments'
import { useTabsStore } from '../../stores/tabs'
import { useTransferStore } from '../../stores/transfer'
import { useWorkspacesStore } from '../../stores/workspaces'
import Icon from '../ui/Icon.vue'
import IconButton from '../ui/IconButton.vue'

const tabs = useTabsStore()
const environments = useEnvironmentsStore()
const transfer = useTransferStore()
const workspaces = useWorkspacesStore()
const { walked, count, percent, hidden, dismiss } = useGettingStarted()

const expanded = ref(false)

function freshRequest(): void {
  if (tabs.activeKind !== TabKind.TabKindRequest) void tabs.newTab()
}

/** A row opens the place the step is walked; what the person does there is their own. A request has
 *  no place of its own yet, so those two rows lay out a fresh one. */
const places: Record<string, () => void> = {
  send: freshRequest,
  save: freshRequest,
  env: () => environments.openSheet(),
  import: () => transfer.askImport(),
  capture: () => void tabs.openCapture(),
  ws: () => workspaces.openCreate(),
}
</script>

<template>
  <div v-if="!hidden" class="gs">
    <div class="gs-head">
      <button type="button" class="gs-toggle" :aria-expanded="expanded" @click="expanded = !expanded">
        <span class="gs-title">{{ t('gettingStarted.title') }}</span>
        <span class="gs-count">{{ t('gettingStarted.of', { n: count, total: WELCOME_STEPS.length }) }}</span>
        <Icon name="ChevronDown" :size="10" :stroke-width="2.8" class="gs-chev" :class="{ up: !expanded }" />
      </button>
      <IconButton :hint="t('gettingStarted.hide')" @click="dismiss()">
        <Icon name="X" :size="9" :stroke-width="1.5" />
      </IconButton>
    </div>
    <div
      class="gs-bar"
      role="progressbar"
      :aria-label="t('gettingStarted.title')"
      aria-valuemin="0"
      :aria-valuemax="WELCOME_STEPS.length"
      :aria-valuenow="count"
    >
      <div class="gs-fill" :style="{ width: `${percent}%` }"></div>
    </div>

    <div v-if="expanded" class="gs-rows">
      <button
        v-for="step in WELCOME_STEPS"
        :key="step.key"
        type="button"
        class="gs-row"
        :class="{ done: walked(step.key) }"
        @click="places[step.key]?.()"
      >
        <span v-if="walked(step.key)" class="gs-tick">
          <Icon name="Check" :size="9" :stroke-width="3.6" />
        </span>
        <span v-else class="gs-ring"></span>
        <span class="gs-label">{{ t(step.label) }}</span>
      </button>
      <button type="button" class="gs-link" @click="tabs.openWelcome()">
        {{ t('gettingStarted.link') }}
      </button>
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.gs {
  @apply flex flex-col flex-none;
  padding: 0.25rem 0.5rem 0.5rem;
  border-top: 1px solid var(--line2);
  --wails-draggable: no-drag;
}

.gs-head {
  @apply flex items-center flex-none;
  height: 2rem;
  padding-inline-end: 0.125rem;
  border-radius: 0.4375rem;
}

.gs-head:hover {
  background: var(--bg-hover);
}

/* The toggle takes the whole row but the dismiss button. */
.gs-toggle {
  @apply flex flex-1 items-center min-w-0 h-full cursor-default border-0 bg-transparent;
  gap: 0.5rem;
  padding-inline: 0.5rem 0.625rem;
  border-radius: inherit;
  font: inherit;
  font-size: var(--text-12);
  color: var(--text-tertiary);
  text-align: start;
}

.gs-title {
  @apply flex-1 min-w-0 truncate font-semibold;
}

.gs-count {
  @apply flex-none;
}

.gs-chev {
  @apply flex-none;
  transition: transform 0.15s ease;
}

.gs-chev.up {
  transform: rotate(180deg);
}

.gs-bar {
  @apply flex-none overflow-hidden;
  height: 2px;
  margin: 0 0.5rem 0.125rem;
  border-radius: 1px;
  background: var(--chip);
}

.gs-fill {
  @apply h-full;
  background: var(--accent);
  transition: width 0.3s ease;
}

.gs-rows {
  @apply flex flex-col overflow-auto;
  max-height: 40vh;
  gap: 1px;
  padding-top: 0.25rem;
}

.gs-row {
  @apply flex items-center flex-none cursor-default border-0 bg-transparent;
  height: 1.75rem;
  padding: 0 0.5rem;
  gap: 0.5625rem;
  border-radius: 0.375rem;
  font: inherit;
  color: var(--text);
  text-align: start;
}

.gs-row:hover {
  background: var(--bg-hover);
}

.gs-row:focus-visible {
  outline-offset: -2px;
}

.gs-row.done {
  color: var(--text-tertiary);
}

.gs-tick,
.gs-ring {
  @apply flex items-center justify-center flex-none rounded-full;
  width: 0.875rem;
  height: 0.875rem;
}

.gs-tick {
  background: var(--green);
  color: var(--bg);
}

.gs-ring {
  border: 1.5px solid var(--text-tertiary);
}

.gs-label {
  @apply flex-1 min-w-0 truncate;
}

.gs-link {
  @apply self-start cursor-pointer border-0 bg-transparent text-accent;
  padding: 0.25rem 0.5rem 0.125rem;
  font: inherit;
  font-size: var(--text-12);
}

.gs-link:hover {
  text-decoration: underline;
}
</style>
