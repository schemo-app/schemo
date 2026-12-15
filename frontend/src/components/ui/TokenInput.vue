<script setup lang="ts">
import { computed, nextTick, useAttrs, useTemplateRef } from 'vue'
import VarToken from './VarToken.vue'
import { vVarPeek } from '../../lib/varPeek'
import { parseTokens, tokenSegments } from '../../lib/vars'

// A field whose {{variables}} are marked: the text is drawn again over the field, the field's own
// text made clear, and the drawing scrolls with the field. Text that runs to several lines is left
// plain. The field and the drawing both carry `token-text`, so a caller sets the text's font and
// padding on that class and the field's box on `token-field`. `textClass` goes on both.
defineOptions({ inheritAttrs: false })
const { value, multiline = false, textClass } = defineProps<{
  value: string
  multiline?: boolean
  textClass?: string
}>()
const emit = defineEmits<{ input: [value: string] }>()

const attrs = useAttrs()
const fieldAttrs = computed(() => {
  const { class: _, ...rest } = attrs
  return rest
})
const field = useTemplateRef<HTMLInputElement | HTMLTextAreaElement>('field')
const overlay = useTemplateRef<HTMLElement>('overlay')

const covered = computed(() => !value.includes('\n') && value.trim() !== '' && parseTokens(value).length > 0)
const segments = computed(() => (covered.value ? tokenSegments(value) : []))

// After a keystroke the drawing is one tick behind the field.
async function follow() {
  await nextTick()
  if (!field.value || !overlay.value) return
  overlay.value.scrollLeft = field.value.scrollLeft
  overlay.value.scrollTop = field.value.scrollTop
}

function onInput(event: Event) {
  emit('input', (event.target as HTMLInputElement | HTMLTextAreaElement).value)
  void follow()
}
</script>

<template>
  <div class="token-input" :class="attrs.class">
    <component
      :is="multiline ? 'textarea' : 'input'"
      ref="field"
      v-var-peek
      spellcheck="false"
      autocorrect="off"
      autocapitalize="off"
      v-bind="fieldAttrs"
      :value
      class="token-text token-field"
      :class="[textClass, { veiled: covered }]"
      @input="onInput"
      @scroll="follow"
    />
    <span v-if="covered" ref="overlay" class="token-text token-overlay" :class="[textClass, { area: multiline }]" aria-hidden="true">
      <template v-for="(segment, index) in segments" :key="index">
        <VarToken v-if="segment.tokenName" :name="segment.tokenName" :text="segment.text" />
        <span v-else>{{ segment.text }}</span>
      </template>
    </span>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.token-input {
  @apply relative flex min-w-0;
}

.token-field.veiled {
  color: transparent;
  caret-color: var(--text);
}

.token-overlay {
  @apply absolute inset-0 flex items-center overflow-hidden pointer-events-none;
  white-space: pre;
}

.token-overlay.area {
  @apply items-start;
}
</style>
