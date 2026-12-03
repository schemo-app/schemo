<script setup lang="ts">
import { nextTick, useTemplateRef } from 'vue'

// The framed list a team is drawn in, here and in the new-workspace form: people, a section heading
// for those invited, and the invite line kept at the foot while the list scrolls.
const scroller = useTemplateRef<HTMLElement>('scroller')

async function scrollToEnd() {
  await nextTick()
  scroller.value?.scrollTo({ top: scroller.value.scrollHeight, behavior: 'smooth' })
}

defineExpose({ scrollToEnd })
</script>

<template>
  <div class="people-list">
    <div ref="scroller" class="scroll">
      <slot />
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.people-list {
  @apply min-h-0 flex flex-col overflow-hidden rounded-[0.625rem] border border-border;
  flex: 0 1 auto;
}

.scroll {
  @apply min-h-0 overflow-auto;
  flex: 0 1 auto;
}

.scroll > :slotted(.people-section) {
  @apply flex items-end section-label;
  height: 2.25rem;
  padding: 0 0.75rem 0.375rem;
  box-shadow: inset 0 1px 0 var(--line2);
}
</style>
