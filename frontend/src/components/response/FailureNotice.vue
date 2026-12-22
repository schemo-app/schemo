<script setup lang="ts">
import { computed } from 'vue'
import { useCopyFeedback } from '../../composables/useCopyFeedback'
import { recordFailure, type FailedRecord } from '../../lib/requestRecord'
import { t } from '../../i18n'
import Icon from '../ui/Icon.vue'
import IconButton from '../ui/IconButton.vue'

// Why a request got no proper answer, always on one line. The system's own words are too long for it:
// they show on hover and can be copied.
const { record } = defineProps<{ record: FailedRecord }>()

const failure = computed(() => recordFailure(record))
const { copied, copy } = useCopyFeedback()
</script>

<template>
  <div v-if="failure" class="failure" role="alert">
    <span class="failure-text cap-line" :title="failure.details || failure.text">{{ failure.text }}</span>
    <IconButton
      v-if="failure.details"
      variant="bare"
      size="bar"
      :hint="copied ? t('common.copied') : t('response.copyFailure')"
      @click="copy(failure.details)"
    >
      <Icon :name="copied ? 'Check' : 'Copy'" :size="14" />
    </IconButton>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.failure {
  @apply flex items-center gap-2 min-w-0 text-red text-12;
}

.failure-text {
  @apply flex-1 min-w-0 truncate;
}

.failure :deep(.icon-btn),
.failure :deep(.icon-btn:hover:not(:disabled)) {
  color: inherit;
}
</style>
