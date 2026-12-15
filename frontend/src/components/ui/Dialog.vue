<script setup lang="ts">
import { DialogContent, DialogOverlay, DialogPortal, DialogRoot, type DialogRootProps } from 'reka-ui'

// The one window over the window: its dimmed backdrop, its layer, its card and how it comes and
// goes. `glass` is the translucent card of palettes and small questions, `cover` the solid one of
// forms and managers. `above` lifts it over another dialog that opened it. Every other attribute
// goes to the card, whose width a caller can widen through `--dialog-max-width`.
defineOptions({ inheritAttrs: false })

const { placement, tone = 'glass', above = false } = defineProps<
  Omit<DialogRootProps, 'open'> & {
    placement?: 'center' | 'top'
    tone?: 'glass' | 'cover'
    above?: boolean
  }
>()

const open = defineModel<boolean>('open')
</script>

<template>
  <DialogRoot v-model:open="open">
    <DialogPortal>
      <DialogOverlay :class="['dialog-overlay', tone, { above }]" />
      <div class="dialog-layout" :class="{ 'dialog-top': placement === 'top', above }">
        <DialogContent :aria-describedby="undefined" v-bind="$attrs" :class="['dialog', tone]">
          <slot />
        </DialogContent>
      </div>
    </DialogPortal>
  </DialogRoot>
</template>

<style scoped>
@reference "../../style.css";

.dialog-overlay {
  @apply fixed inset-0 z-1500;
  background: rgba(0, 0, 0, 0.22);
  animation: dialog-overlay-in 0.15s ease;
}

.dialog-overlay.cover {
  background: rgba(0, 0, 0, 0.28);
}

.dialog-overlay[data-state='closed'] {
  animation: dialog-overlay-out 0.12s ease-in forwards;
}

.dialog-layout {
  @apply fixed inset-0 z-1500 flex items-center justify-center pointer-events-none;
}

.dialog-overlay.above,
.dialog-layout.above {
  z-index: 1600;
}

.dialog-top {
  align-items: flex-start;
  padding-top: 5.75rem;
}

.dialog {
  @apply relative pointer-events-auto;
  max-width: var(--dialog-max-width, 90vw);
  background: var(--glass-overlay);
  backdrop-filter: var(--blur-overlay);
  border: 1px solid var(--glass-overlay-border);
  border-radius: 0.875rem;
  box-shadow: var(--glass-overlay-shadow);
  animation: dialog-in 0.16s cubic-bezier(0.2, 0.8, 0.2, 1);
}

.dialog.cover {
  background: var(--bg);
  backdrop-filter: none;
  border: 0;
  box-shadow: var(--popshadow);
}

.dialog[data-state='closed'] {
  animation: dialog-out 0.12s ease-in forwards;
}

@keyframes dialog-overlay-in {
  from {
    opacity: 0;
  }
  to {
    opacity: 1;
  }
}

@keyframes dialog-overlay-out {
  from {
    opacity: 1;
  }
  to {
    opacity: 0;
  }
}

@keyframes dialog-in {
  from {
    opacity: 0;
    scale: 0.97;
  }
}

@keyframes dialog-out {
  from {
    opacity: 1;
  }
  to {
    opacity: 0;
  }
}
</style>
