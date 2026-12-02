<script setup lang="ts">
import { computed } from 'vue'
import Icon from '../ui/Icon.vue'
import { t } from '../../i18n'

// The page's address as it is handed out, with a lock for a page behind a password.
const props = defineProps<{ url: string; locked: boolean }>()
defineEmits<{ copy: [] }>()
const address = computed(() => props.url.replace(/^https?:\/\//, ''))
</script>

<template>
  <div class="address">
    <span class="address-text" :title="props.url">{{ address }}</span>
    <span v-if="props.locked" class="address-lock" :title="t('publications.visPassword')">
      <Icon name="Lock" :size="12" :stroke-width="1.9" />
    </span>
    <button type="button" class="address-copy" :title="t('publications.copyLink')" :aria-label="t('publications.copyLink')"
      @click="$emit('copy')"><Icon name="Copy" :size="14" /></button>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.address {
  @apply flex items-center min-w-0;
  height: 2.125rem;
  padding: 0 0.75rem;
  gap: 0.5rem;
  border-radius: 0.5rem;
  background: var(--bg-inset);
  box-shadow: inset 0 0 0 1px var(--border-strong);
  box-sizing: border-box;
  font-family: var(--mono);
  font-size: var(--text-13);
}

.address-text {
  @apply flex-1 min-w-0 truncate;
}

.address-lock {
  @apply flex flex-none text-text-tertiary;
}

.address-copy {
  @apply flex items-center justify-center flex-none border-0 bg-transparent text-text-secondary cursor-pointer;
  width: 1.625rem;
  height: 1.625rem;
  margin-right: -0.375rem;
  padding: 0;
  border-radius: 0.375rem;
}

.address-copy:hover {
  background: var(--bg-hover);
  color: var(--text);
}
</style>
