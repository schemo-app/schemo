<script setup lang="ts">
import { computed, watch } from 'vue'
import { Window } from '@wailsio/runtime'
import CaptionClose from '../components/ui/CaptionClose.vue'
import { useAppInfo } from '../composables/useAppInfo'
import { usePlatform } from '../composables/usePlatform'
import { useUpdateCheck } from '../composables/useUpdateCheck'
import Button from '../components/ui/Button.vue'
import { t } from '../i18n'
import { formatVersion } from '../lib/format'
import logoUrl from '../assets/logo.svg'

const { customTitlebar } = usePlatform()
const { phase, latest, available, notes, error, development, install, skip } = useUpdateCheck()
const { name: appName, versionLabel } = useAppInfo()

const busy = computed(() => phase.value === 'installing')
const installLabel = computed(() => {
  switch (phase.value) {
    case 'downloading':
      return t('update.downloading')
    case 'installing':
      return t('update.installing')
    default:
      return t('update.installAndRestart')
  }
})

// The name arrives after the window opens, so the title is written again when it does.
watch(
  appName,
  () => void Window.SetTitle(t('update.title', { app: appName.value || 'Schemo' })),
  { immediate: true }
)

async function onSkip() {
  await skip()
  if (phase.value === 'uptodate') Window.Close()
}
</script>

<template>
  <div class="update-window">
    <header v-if="customTitlebar" class="update-bar">
      <span class="update-bar-title">{{ t('update.title', { app: appName || 'Schemo' }) }}</span>
      <CaptionClose @close="Window.Close()" />
    </header>
    <div v-else class="update-bar-mac"></div>

    <main class="update-body">
      <div class="update-head">
        <img class="update-icon" :src="logoUrl" :alt="appName" draggable="false" />
        <div class="update-heading">
          <h1 class="update-title">
            {{ available ? t('update.available', { version: formatVersion(latest) }) : t('update.none') }}
          </h1>
          <p class="update-subtitle">
            {{ phase === 'downloaded'
              ? t('update.readyToInstall')
              : t('update.current', { app: appName || 'Schemo', version: versionLabel || '…' }) }}
          </p>
        </div>
      </div>

      <div class="update-whats-new">
        <h2 class="update-label">{{ t('update.whatsNew') }}</h2>
        <div class="update-notes">
          <ul v-if="notes.length">
            <li v-for="(note, index) in notes" :key="index" class="update-note">
              <span class="update-note-dot" aria-hidden="true"></span>
              <span>{{ note }}</span>
            </li>
          </ul>
          <p v-else class="update-empty">{{ t('update.noNotes') }}</p>
        </div>
      </div>

      <div class="update-actions">
        <button v-if="available && !development" type="button" class="update-skip" :disabled="busy || phase === 'downloading'" @click="onSkip">
          {{ t('update.skip') }}
        </button>
        <span v-else></span>
        <div class="update-actions-right">
          <Button variant="outline" size="lg" :disabled="busy" @click="Window.Close()">
            {{ t('update.remindLater') }}
          </Button>
          <Button
            v-if="!development"
            variant="primary"
            size="lg"
            :disabled="busy || !available || phase === 'downloading'"
            @click="install"
          >
            {{ installLabel }}
          </Button>
        </div>
      </div>

      <p v-if="development" class="update-source-note">{{ t('update.devBuild') }}</p>

      <p v-if="error" class="update-error">{{ error }}</p>
    </main>
  </div>
</template>

<style scoped>
@reference "../style.css";

.update-window {
  @apply h-full flex flex-col bg-bg-panel text-text select-none;
}

.update-bar-mac {
  @apply flex-none;
  height: 3.125rem;
  --wails-draggable: drag;
}

.update-bar {
  @apply relative flex-none h-13 flex items-center justify-start px-3;
  border-bottom: 1px solid var(--glass-chrome-border);
  background: var(--glass-chrome);
  backdrop-filter: var(--blur-chrome);
  --wails-draggable: drag;
}

.update-bar-title {
  @apply text-13 font-medium text-text-secondary;
}

.update-bar .cap-btn {
  @apply absolute end-0;
}

.update-body {
  @apply flex-1 min-h-0 flex flex-col gap-4.5 px-7.5 pt-7 pb-6;
}

.update-head {
  @apply flex items-start gap-4 flex-none;
}

.update-icon {
  @apply w-14 h-14 flex-none;
  filter: drop-shadow(0 0.5rem 0.875rem rgba(106, 108, 255, 0.35));
  -webkit-user-drag: none;
  user-drag: none;
}

.update-heading {
  @apply flex flex-col gap-0.5 pt-0.5 min-w-0;
}

.update-title {
  @apply text-19 font-bold tracking-[-0.01em];
}

.update-subtitle {
  @apply text-13 text-text-secondary;
}

.update-whats-new {
  @apply flex flex-col gap-1.5 flex-1 min-h-0;
}

.update-label {
  @apply text-12 font-semibold uppercase tracking-[0.06em] text-text-tertiary flex-none;
}

.update-notes {
  @apply flex-1 min-h-30 overflow-y-auto rounded-lg border border-border bg-bg-sidebar px-3.5 py-3;
}

.update-note {
  @apply flex gap-2 py-1.5 text-13 leading-[1.5];
}

.update-note-dot {
  @apply w-1 h-1 rounded-full flex-none mt-1.5;
  background: var(--text-tertiary);
}

.update-empty {
  @apply m-0 text-13 text-text-tertiary;
}

.update-actions {
  @apply flex items-center justify-between gap-2.5 pt-1.5 flex-none;
}

.update-skip {
  @apply bg-transparent border-none p-0 mt-1.5 text-13 text-text-tertiary cursor-pointer;
  font: inherit;
  font-size: var(--text-13);
}

.update-skip:hover:not(:disabled) {
  @apply text-text;
  text-decoration: underline;
}

.update-skip:disabled {
  @apply opacity-50 cursor-default;
}

.update-actions-right {
  @apply flex items-center gap-2 mt-1.5;
}

.update-error {
  @apply m-0 text-13 text-red flex-none;
}

.update-source-note {
  @apply m-0 text-13 text-text-secondary leading-[1.5] flex-none pt-4;
  border-top: 1px solid var(--border);
}
</style>
