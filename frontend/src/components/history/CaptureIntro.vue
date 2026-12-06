<script setup lang="ts">
import { computed } from 'vue'
import { DropdownMenuRoot as DropdownMenu, DropdownMenuTrigger } from 'reka-ui'
import { Browser } from '@wailsio/runtime'
import { t } from '../../i18n'
import { EXTENSION_STORES } from '../../lib/extensions'
import Button from '../ui/Button.vue'
import DropdownMenuContent from '../ui/DropdownMenuContent.vue'
import DropdownMenuItem from '../ui/DropdownMenuItem.vue'
import Icon from '../ui/Icon.vue'
import PageIntro from '../ui/PageIntro.vue'
import Spinner from '../ui/Spinner.vue'
import CaptureStatus from './CaptureStatus.vue'

// What the capture page is before a browser ever connected: the steps to install the extension,
// the stores to get it from, and the wait for it.
defineProps<{ status: string }>()

const introSteps = computed(() => [
  { title: t('capture.stepInstall'), note: t('capture.stepInstallNote') },
  { title: t('capture.stepOpen'), note: t('capture.stepOpenNote') },
  { title: t('capture.stepEnable'), note: t('capture.stepEnableNote') },
])

function openInstall(url: string) {
  void Browser.OpenURL(url)
}
</script>

<template>
  <header class="cap-intro-head">
    <span class="cap-intro-label">{{ t('sidebar.capture') }}</span>
    <CaptureStatus :text="status" />
  </header>
  <div class="cap-intro">
    <PageIntro icon="Puzzle" :title="t('capture.introTitle')" :text="t('capture.introNote')" />

    <div class="intro-steps">
      <div v-for="(step, i) in introSteps" :key="step.title" class="intro-step">
        <span class="intro-num" :class="{ now: i === 0 }">{{ i + 1 }}</span>
        <span class="intro-step-text">
          <span class="intro-step-title">{{ step.title }}</span>
          <span class="intro-step-note">{{ step.note }}</span>
        </span>
      </div>
    </div>

    <div class="intro-install">
      <DropdownMenu>
        <DropdownMenuTrigger as-child>
          <Button variant="primary" size="lg">
            <Icon name="Download" :size="12" />
            <span>{{ t('capture.install') }}</span>
            <Icon name="ChevronDown" :size="12" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start">
          <DropdownMenuItem v-for="listing in EXTENSION_STORES" :key="listing.name" @select="openInstall(listing.url)">
            <span class="flex-1">{{ listing.name }}</span>
            <Icon name="ArrowUpRight" :size="12" class="shrink-0 text-text-tertiary" />
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <span class="flex-1 min-w-0"></span>
      <span class="intro-wait">
        <Spinner />
        {{ t('capture.waiting') }}
      </span>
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
  padding: 2rem 1.5rem;
}

.intro-steps {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(13.75rem, 1fr));
  max-width: 67.5rem;
  margin-top: 1.75rem;
  gap: 0.75rem;
}

.intro-step {
  @apply flex flex-col;
  gap: 0.625rem;
  padding: 1rem;
  border-radius: 0.625rem;
  box-shadow: inset 0 0 0 1px var(--border);
}

.intro-num {
  @apply flex items-center justify-center flex-none font-semibold;
  width: 1.375rem;
  height: 1.375rem;
  border-radius: 999px;
  box-shadow: inset 0 0 0 1px var(--border);
  color: var(--text-tertiary);
  font-size: var(--text-12);
  font-variant-numeric: tabular-nums;
}

.intro-num.now {
  box-shadow: inset 0 0 0 1px var(--accent);
  background: var(--accent-soft);
  color: var(--accent);
}

.intro-step-text {
  @apply flex flex-col;
  gap: 0.1875rem;
}

.intro-step-title {
  @apply font-medium;
}

.intro-step-note {
  color: var(--text-tertiary);
  font-size: var(--text-13);
  line-height: 1.45;
  text-wrap: pretty;
}

.intro-install {
  @apply flex items-center flex-wrap;
  max-width: 67.5rem;
  margin-top: 1.75rem;
  gap: 0.625rem 1rem;
}

.intro-wait {
  @apply flex items-center;
  gap: 0.5625rem;
  color: var(--text-tertiary);
  font-size: var(--text-13);
}
</style>
