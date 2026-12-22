<script setup lang="ts">
import { computed } from 'vue'
import Confirm from '../ui/Confirm.vue'
import { useMcp } from '../../composables/useMcp'
import { dotOf } from '../../lib/environmentPalette'
import { t } from '../../i18n'

// Only the masked address is shown, so the prompt never carries a secret.

const { question, answerSend } = useMcp()

const note = computed(() => {
  const ask = question.value
  if (!ask) return ''
  return t('mcp.confirmNote', { agent: ask.agent, method: ask.method, url: ask.url })
})

const environment = computed(() =>
  t('titlebar.environment', { name: question.value?.environment || t('titlebar.noEnvironment') }),
)
</script>

<template>
  <Confirm
    v-if="question"
    :title="t('mcp.confirmTitle')"
    :cancel="t('mcp.confirmDeny')"
    :action="t('mcp.confirmAllow')"
    tone="primary"
    @close="answerSend(false)"
    @confirm="answerSend(true)"
  >
    <p class="note">{{ note }}</p>
    <p class="environment">
      <span v-if="question.environment" class="dot" :style="{ background: dotOf(question.color ?? '') }"></span>
      {{ environment }}
    </p>
  </Confirm>
</template>

<style scoped>
@reference "../../style.css";

.note {
  @apply m-0 text-13 text-text-secondary;
  line-height: 1.55;
  word-break: break-all;
}

.environment {
  @apply m-0 mt-2 flex items-center gap-2 text-13 font-semibold;
}

.dot {
  @apply flex-none rounded-full;
  width: 0.4375rem;
  height: 0.4375rem;
}
</style>
