<script setup lang="ts">
import { computed } from 'vue'
import { Browser } from '@wailsio/runtime'
import { t } from '../../i18n'
import { EXTENSION_STORES } from '../../lib/extensions'
import Button from '../ui/Button.vue'
import Icon from '../ui/Icon.vue'
import Spinner from '../ui/Spinner.vue'
import CaptureStatus from './CaptureStatus.vue'

// What the capture page is before a browser ever connected: the steps to install the extension,
// the stores to get it from, and the wait for it.
defineProps<{ status: string }>()

const [mainStore, ...otherStores] = EXTENSION_STORES

const steps = computed(() => [
  { title: t('capture.stepInstall'), note: t('capture.stepInstallNote') },
  { title: t('capture.stepOpen'), note: t('capture.stepOpenNote') },
  { title: t('capture.stepEnable'), note: t('capture.stepEnableNote') },
])

function openStore(url: string) {
  void Browser.OpenURL(url)
}
</script>

<template>
  <header class="cap-intro-head">
    <span class="cap-intro-label">{{ t('sidebar.capture') }}</span>
    <CaptureStatus :text="status" />
  </header>
  <div class="cap-intro">
    <div class="intro-column">
      <p class="intro-note">{{ t('capture.introNote') }}</p>

      <ol class="intro-steps">
        <li v-for="(step, i) in steps" :key="step.title" class="intro-step">
          <span class="intro-num" :class="{ now: i === 0 }">{{ i + 1 }}</span>
          <div class="intro-step-text">
            <span class="intro-step-title">{{ step.title }}</span>
            <span class="intro-step-note">{{ step.note }}</span>
            <div v-if="i === 0" class="intro-install">
              <Button variant="primary" size="field" @click="openStore(mainStore.url)">
                <Icon name="Download" :size="12" />
                {{ t('capture.install', { browser: mainStore.name }) }}
              </Button>
              <span class="intro-others">
                {{ t('capture.alsoFor') }}
                <button v-for="store in otherStores" :key="store.name" type="button" class="intro-store" @click="openStore(store.url)">
                  {{ store.name }}
                </button>
              </span>
            </div>
          </div>
        </li>
      </ol>

      <div class="intro-wait" role="status">
        <Spinner />
        {{ t('capture.waiting') }}
      </div>
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.cap-intro-head {
  @apply flex items-center flex-none flex-wrap;
  min-height: 4rem;
  gap: 0.5rem 0.875rem;
  padding: 0.5rem 1.5rem;
  border-bottom: 1px solid var(--border);
}

.cap-intro-label {
  @apply text-17 font-semibold;
  letter-spacing: -0.01em;
}

.cap-intro {
  @apply flex-1 min-h-0 overflow-auto;
  padding: 1.5rem 1.5rem 2.5rem;
}

.intro-column {
  max-width: 40rem;
}

.intro-note {
  @apply m-0 text-14 text-text-secondary;
  padding-bottom: 1.25rem;
  line-height: 1.55;
  text-wrap: pretty;
}

.intro-steps {
  @apply m-0 list-none p-0;
}

.intro-step {
  @apply flex items-start;
  gap: 0.875rem;
  padding: 1rem 0;
  border-top: 1px solid var(--line2);
}

.intro-num {
  @apply flex items-center justify-center flex-none rounded-full text-12 text-text-tertiary font-semibold;
  width: 1.375rem;
  height: 1.375rem;
  box-shadow: inset 0 0 0 1px var(--border);
  font-variant-numeric: tabular-nums;
}

.intro-num.now {
  box-shadow: inset 0 0 0 1px var(--accent);
  background: var(--accent-soft);
  color: var(--accent-ink);
}

.intro-step-text {
  @apply flex flex-1 flex-col min-w-0;
  gap: 0.1875rem;
  padding-top: 0.125rem;
}

.intro-step-title {
  @apply font-medium;
}

.intro-step-note {
  @apply text-13 text-text-tertiary;
  line-height: 1.45;
  text-wrap: pretty;
}

.intro-install {
  @apply flex items-center flex-wrap;
  gap: 0.5rem 0.875rem;
  padding-top: 0.625rem;
}

.intro-others {
  @apply flex flex-wrap text-13 text-text-tertiary;
  gap: 0.375rem;
}

.intro-store {
  @apply cursor-pointer border-0 bg-transparent p-0 text-accent;
  font: inherit;
}

.intro-store:hover {
  text-decoration: underline;
}

.intro-wait {
  @apply flex items-center text-13 text-text-tertiary;
  gap: 0.5625rem;
  padding-top: 1rem;
  border-top: 1px solid var(--line2);
}
</style>
