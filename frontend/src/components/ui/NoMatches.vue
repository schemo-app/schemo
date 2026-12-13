<script setup lang="ts">
import { t } from '../../i18n'

// What an empty search says: what was asked, and the way back to the whole list.
const query = defineModel<string>({ required: true })

function reset() {
  // The link goes away with the query, so the focus returns to the field that held it.
  const field = Array.from(document.querySelectorAll('input')).find((input) => input.value === query.value)
  query.value = ''
  field?.focus()
}
</script>

<template>
  <div>
    {{ t('common.noMatches', { query: query.trim() }) }}
    <button type="button" class="reset" @click="reset">{{ t('common.resetSearch') }}</button>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.reset {
  @apply cursor-pointer border-0 bg-transparent p-0 text-accent;
  font: inherit;
}

.reset:hover {
  text-decoration: underline;
}
</style>
