<script setup lang="ts">
import { watch } from 'vue'
import { Window } from '@wailsio/runtime'
import { usePlatform } from '../../composables/usePlatform'
import CaptionClose from '../ui/CaptionClose.vue'

// The bar of a small window (about, settings, the update): its name, written to the system as
// well, and the close button where the window draws its own frame. On macOS the system's traffic
// lights stand at the left of a plain drag area; `framed` gives it the glass and the name centred
// between them.
const { title, framed = false, strong = false } = defineProps<{
  title: string
  framed?: boolean
  strong?: boolean
}>()

const { customTitlebar } = usePlatform()

watch(() => title, (name) => void Window.SetTitle(name), { immediate: true })
</script>

<template>
  <header v-if="customTitlebar" class="window-bar">
    <span class="window-bar-title" :class="{ strong }">{{ title }}</span>
    <CaptionClose @close="Window.Close()" />
  </header>
  <div v-else class="window-bar-mac" :class="{ framed }">
    <span v-if="framed" class="window-bar-title" :class="{ strong }">{{ title }}</span>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.window-bar-mac {
  @apply flex-none;
  height: 3.125rem;
  --wails-draggable: drag;
}

.window-bar-mac.framed {
  @apply flex items-center justify-center border-b;
  background-image: linear-gradient(var(--glass-chrome), var(--glass-chrome));
  backdrop-filter: var(--blur-chrome);
  border-color: var(--glass-chrome-border);
}

.window-bar {
  @apply relative flex-none h-13 flex items-center justify-start px-3;
  border-bottom: 1px solid var(--glass-chrome-border);
  background: var(--glass-chrome);
  backdrop-filter: var(--blur-chrome);
  --wails-draggable: drag;
}

.window-bar-title {
  @apply text-13 font-medium text-text-secondary;
}

.window-bar-title.strong {
  @apply font-semibold text-text;
}

.window-bar :deep(.cap-btn) {
  @apply absolute end-0;
}
</style>
