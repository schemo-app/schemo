<script setup lang="ts">
import DialogButton from './DialogButton.vue'
import Modal from './Modal.vue'
import SheetRow from './SheetRow.vue'
import type { SheetLine } from '../../composables/useSheetLines'
import { t } from '../../i18n'

// A question before an action: what is about to happen and what it touches, the way back, and the
// one way forward. Cancelling and closing are the same answer. Most questions guard a loss, so the
// action is drawn as one unless `tone` says otherwise.
const {
  open = true,
  description = '',
  rows = [],
  tone = 'danger',
  disabled = false,
  cancel = '',
} = defineProps<{
  open?: boolean
  title: string
  description?: string
  rows?: SheetLine[]
  action: string
  tone?: 'primary' | 'danger'
  disabled?: boolean
  /** The way back, when it is more than "Cancel". */
  cancel?: string
}>()

const emit = defineEmits<{ close: []; confirm: [] }>()
</script>

<template>
  <Modal :open :title :description variant="ask" @close="emit('close')">
    <div v-if="rows.length" class="rows">
      <SheetRow v-for="row in rows" :key="row.label" v-bind="row" />
    </div>
    <slot />
    <template #foot>
      <DialogButton @click="emit('close')">{{ cancel || t('common.cancel') }}</DialogButton>
      <DialogButton
        :primary="tone === 'primary'"
        :danger="tone === 'danger'"
        :disabled
        @click="emit('confirm')"
      >
        {{ action }}
      </DialogButton>
    </template>
  </Modal>
</template>

<style scoped>
@reference "../../style.css";

.rows {
  @apply flex flex-col gap-0.5;
}
</style>
