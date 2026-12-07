<script setup lang="ts">
import Icon from '../ui/Icon.vue'
import Checkbox from '../ui/Checkbox.vue'
import { t } from '../../i18n'

const {
  enabled,
  name,
  rowId,
  namePlaceholder,
  grabbable = false,
  checkable = true,
  nameReadonly = false,
  removable = true,
  hint = '',
  required = false,
} = defineProps<{
  enabled: boolean
  name: string
  /** The row's own id, written on the field: it is how a pane puts the caret in a row it just made. */
  rowId: string
  namePlaceholder: string
  grabbable?: boolean
  checkable?: boolean
  /** A name that is not the row's to change: a path parameter takes it from the address. */
  nameReadonly?: boolean
  removable?: boolean
  /** The type an API description declares for the row, written beside its name. */
  hint?: string
  /** The description says the API needs the row. */
  required?: boolean
}>()

const emit = defineEmits<{
  toggle: []
  rename: [value: string]
  remove: []
  grab: [event: PointerEvent]
}>()

</script>

<template>
  <div class="kv-row" :class="{ off: !enabled }" :data-kv="rowId">
    <span v-if="grabbable" class="kv-anchor">
      <button
        type="button"
        class="kv-grip"
        :title="t('request.pane.reorder')"
        @pointerdown="emit('grab', $event)"
      >
        <Icon name="GripVertical" :size="12" />
      </button>
    </span>
    <Checkbox
      v-if="checkable"
      :model-value="enabled"
      :title="enabled ? t('request.pane.sent') : t('request.pane.skipped')"
      @update:model-value="emit('toggle')"
    />
    <span class="kv-cell">
      <input
        :value="name"
        :data-row="rowId"
        class="kv-input mono"
        :placeholder="namePlaceholder"
        :readonly="nameReadonly"
        spellcheck="false"
        autocorrect="off"
        autocapitalize="off"
        @input="emit('rename', ($event.target as HTMLInputElement).value)"
      />
      <span v-if="hint || required" class="kv-hint mono"
        >{{ hint }}<span v-if="required" class="kv-required" aria-hidden="true">*</span
        ><span v-if="required" class="sr-only">{{ t('request.schema.required') }}</span></span>
    </span>
    <span class="kv-cell"><slot /></span>
    <span v-if="$slots.desc" class="kv-cell"><slot name="desc" /></span>
    <span class="kv-tools">
      <slot name="tools" />
      <button
        v-if="removable"
        type="button"
        class="kv-remove"
        :title="t('request.pane.remove')"
        @click="emit('remove')"
      >
        <Icon name="X" :size="12" />
      </button>
    </span>
  </div>
</template>
