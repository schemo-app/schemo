<script setup lang="ts">
import { useEventListener } from '@vueuse/core'
import { useToast } from '../../composables/useToast'
import { t } from '../../i18n'
import Icon from './Icon.vue'

const { message, kind, action, sticky, clear, runAction } = useToast()

useEventListener('keydown', (event) => {
  if (event.key === 'Escape' && message.value && sticky.value && !event.defaultPrevented) clear()
})
</script>

<template>
  <transition name="toast">
    <div v-if="message" class="toast-layout">
      <div class="toast" role="status">
        <span v-if="kind === 'info'" class="toast-icon ok">
          <Icon name="Check" :size="14" />
        </span>
        <span v-else-if="kind === 'error'" class="toast-icon warn">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round">
            <path d="M12 7.5v6M12 16.8v.2" />
          </svg>
        </span>
        <span class="toast-text">{{ message }}</span>
        <button v-if="action" type="button" class="toast-action" @click="runAction">{{ action.label }}</button>
        <button v-if="sticky" type="button" class="toast-close" :aria-label="t('common.close')" @click="clear">
          <Icon name="X" :size="12" />
        </button>
      </div>
    </div>
  </transition>
</template>

<style scoped>
@reference "../../style.css";

.toast-layout {
  @apply fixed inset-x-0 z-2000 flex justify-center pointer-events-none;
  bottom: 1.25rem;
}

.toast {
  @apply flex items-center pointer-events-auto;
  gap: 0.625rem;
  max-width: 80%;
  padding: 0.5rem 0.875rem 0.5rem 0.75rem;
  border-radius: 0.625rem;
  background: var(--tipbg);
  color: var(--tipink);
  box-shadow: var(--tipsh);
  font-size: var(--text-13);
}

.toast-icon {
  @apply flex flex-none;
}

.toast-icon svg {
  width: 0.875rem;
  height: 0.875rem;
}

.toast-icon.ok {
  color: var(--green);
}

.toast-icon.warn {
  color: var(--orange);
}

.toast-text {
  @apply min-w-0;
}

.toast-action {
  @apply flex flex-none items-center border-0 cursor-default;
  height: 1.75rem;
  margin-block: -0.25rem;
  margin-inline-start: 0.25rem;
  padding: 0 0.625rem;
  border-radius: 0.4375rem;
  background: var(--tipkbd);
  color: inherit;
  font: inherit;
  font-weight: 500;
}

.toast-close {
  @apply flex flex-none items-center justify-center border-0 bg-transparent cursor-default;
  width: 1.5rem;
  height: 1.5rem;
  margin-block: -0.125rem;
  margin-inline-end: -0.5rem;
  border-radius: 0.375rem;
  color: inherit;
  opacity: 0.75;
}

.toast-close:hover {
  opacity: 1;
}

.toast-action:hover {
  background: rgba(255, 255, 255, 0.22);
}

.toast-enter-active {
  transition: opacity 0.18s cubic-bezier(0.2, 0.8, 0.2, 1), translate 0.18s cubic-bezier(0.2, 0.8, 0.2, 1);
}

.toast-leave-active {
  transition: opacity 0.15s ease;
}

.toast-enter-from {
  opacity: 0;
  translate: 0 8px;
}

.toast-leave-to {
  opacity: 0;
}
</style>
