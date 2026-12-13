<script setup lang="ts">
import { onBeforeUnmount, onMounted, useId, useTemplateRef } from 'vue'
import IconButton from '../ui/IconButton.vue'
import Icon from '../ui/Icon.vue'
import { t } from '../../i18n'

// What changed in the release the app is on, or in the one it is being offered. A sheet over the
// settings rather than a window: it answers a question asked here.
defineProps<{
  app: string
  version: string
  line: string
  current: boolean
  notes: string[]
}>()

const emit = defineEmits<{ (e: 'close'): void }>()

// The sheet covers only the pane, so it is a dialog that is not modal: the rail stays live. It takes
// focus when it opens, Escape closes it, and focus goes back to whatever opened it.
const titleId = useId()
const sheet = useTemplateRef<HTMLElement>('sheet')
let opener: Element | null = null

onMounted(() => {
  opener = document.activeElement
  sheet.value?.focus()
})

onBeforeUnmount(() => {
  if (opener instanceof HTMLElement && opener.isConnected) opener.focus()
})

</script>

<template>
  <div class="veil" @click="emit('close')">
    <div
      ref="sheet"
      class="sheet"
      role="dialog"
      :aria-labelledby="titleId"
      tabindex="-1"
      @click.stop
      @keydown.esc.stop="emit('close')"
    >
      <header class="head">
        <div class="lines">
          <h2 :id="titleId" class="title">{{ t('settings.whatsNewTitle', { app }) }}</h2>
          <p class="sub">{{ line }}</p>
        </div>
        <IconButton variant="bare" size="tab" :hint="t('common.close')" @click="emit('close')">
          <Icon name="X" :size="12" />
        </IconButton>
      </header>

      <div class="body">
        <div class="release">
          <span class="release-head">
            <span class="version">{{ version }}</span>
            <!-- The badge says which of the two releases this is: the one running, or the one on
                 offer. Only one of them is ever the case. -->
            <span class="badge" :class="{ offered: !current }">
              {{ current ? t('settings.installedBadge') : t('settings.offeredBadge') }}
            </span>
          </span>
          <ul v-if="notes.length" class="notes">
            <li v-for="(note, index) in notes" :key="index" class="note">
              <span class="dot" aria-hidden="true"></span>
              <span>{{ note }}</span>
            </li>
          </ul>
          <p v-else class="empty">{{ t('update.noNotes') }}</p>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.veil {
  @apply absolute inset-0 flex items-center justify-center z-10;
  background: rgba(20, 22, 30, 0.28);
  padding: 2rem;
}

.sheet {
  @apply flex flex-col w-full max-w-145 max-h-full rounded-xl overflow-hidden bg-bg-panel;
  box-shadow: 0 0 0 1px rgba(0, 0, 0, 0.1), 0 1.5rem 3.75rem rgba(20, 24, 40, 0.28);
}

/* Focus lands on the sheet itself only to put the reader inside it; the sheet is not a control. */
.sheet:focus {
  outline: none;
}

@media (forced-colors: active) {
  .sheet,
  .sheet:focus {
    outline: 1px solid CanvasText;
  }
}

.head {
  @apply flex-none flex items-start justify-between gap-4 border-b border-border;
  padding: 1.125rem 1.25rem 0.875rem;
}

.lines {
  @apply flex flex-col;
  gap: 0.125rem;
}

.title {
  @apply text-17 font-semibold tracking-[-0.01em];
}

.sub {
  @apply text-12 text-text-tertiary;
}

.body {
  @apply flex-1 min-h-0 overflow-y-auto;
  padding: 1.125rem 1.25rem 1.375rem;
}

.release {
  @apply flex flex-col gap-2.5;
}

.release-head {
  @apply flex items-baseline gap-2.5;
}

.version {
  @apply text-15 font-semibold;
}

.badge {
  @apply inline-flex items-center h-5 px-1.5 rounded-[0.25rem] text-11;
  background: var(--green-soft);
  color: var(--green-text);
}

.badge.offered {
  background: var(--accent-soft);
  color: var(--accent-ink);
}

.notes {
  @apply flex flex-col gap-2;
}

.note {
  @apply flex items-start gap-2.5 text-13;
  line-height: 1.55;
}

.dot {
  @apply flex-none rounded-full;
  width: 0.25rem;
  height: 0.25rem;
  margin-top: 0.5rem;
  background: var(--accent);
}

.empty {
  @apply text-13 text-text-tertiary;
}
</style>
