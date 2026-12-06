<script setup lang="ts">
import { useId } from 'vue'
import { DialogTitle } from 'reka-ui'
import Icon from './Icon.vue'
import Dialog from './Dialog.vue'
import { t } from '../../i18n'

const { open, title, description, variant = 'panel' } = defineProps<{
  open: boolean
  title: string
  /** The sentence under the title that says what the choice does; it is the dialog's description. */
  description?: string
  /** wide is a panel for a list of changes with their two-column diffs. It hangs from the top, so
   *  opening one moves nothing above it. */
  variant?: 'panel' | 'ask' | 'wide'
}>()

const emit = defineEmits<{ (e: 'close'): void }>()

const descriptionId = useId()

</script>

<template>
  <Dialog
    :open
    tone="cover"
    :aria-describedby="description ? descriptionId : undefined"
    :placement="variant === 'wide' ? 'top' : undefined"
    :class="[
      'flex flex-col overflow-hidden',
      {
        ask: 'w-130 max-h-[calc(100vh-3rem)]',
        panel: 'w-115 max-h-[calc(100vh-3rem)]',
        wide: 'w-190 max-h-[calc(100vh-7.25rem)]',
      }[variant],
    ]"
    @update:open="(value) => !value && emit('close')"
  >
    <div class="head" :class="variant">
      <slot name="lead" />
      <DialogTitle class="title" :class="variant">{{ title }}</DialogTitle>
      <button
        v-if="variant !== 'ask'"
        type="button"
        class="close"
        :title="t('common.close')"
        @click="emit('close')"
      >
        <Icon name="X" :size="12" />
      </button>
    </div>

    <div class="body" :class="variant">
      <p v-if="description" :id="descriptionId" class="description">{{ description }}</p>
      <slot />
    </div>

    <div v-if="$slots.foot" class="foot" :class="variant">
      <slot name="foot" />
    </div>
  </Dialog>
</template>

<style scoped>
@reference "../../style.css";

.head {
  @apply flex items-center flex-none;
  gap: 0.3125rem;
  padding: 0.875rem 0.75rem 0.375rem 1.25rem;
}

.head.ask {
  padding: 1.5rem 1.5rem 0;
}

.title {
  @apply flex-1 min-w-0 font-semibold;
  font-size: var(--text-14);
}

.title.panel,
.title.wide {
  @apply truncate;
}

.title.ask {
  line-height: 1.35;
  text-wrap: pretty;
}

.close {
  @apply flex items-center justify-center flex-none border-0 cursor-pointer;
  width: 1.75rem;
  height: 1.75rem;
  border-radius: 0.4375rem;
  background: transparent;
  color: var(--text-tertiary);
}

.close:hover {
  background: var(--bg-hover);
  color: var(--text);
}

.body {
  @apply flex flex-col flex-1 min-h-0 overflow-auto;
  gap: 1rem;
  padding: 0.375rem 1.25rem 1.25rem;
}

.description {
  @apply text-13 text-text-secondary;
  line-height: 1.5;
  text-wrap: pretty;
}

.body.ask {
  gap: 0.5rem;
  padding: 0.5rem 1.5rem 0.375rem;
}

.foot {
  @apply flex justify-end flex-none;
  gap: 0.5rem;
  padding: 0 1.25rem 1.125rem;
}

.foot.ask {
  padding: 1.125rem 1.5rem 1.375rem;
}

/* A long list scrolls under the buttons, so they keep their distance from it. The scrollbar's room
   is always taken, or the content would step sideways as the list grows; the padding makes up the
   rest of the usual margin. */
.body.wide {
  overflow-y: scroll;
  padding-inline-end: 0.625rem;
  padding-bottom: 0.5rem;
}

.foot.wide {
  padding-top: 0.75rem;
}
</style>
