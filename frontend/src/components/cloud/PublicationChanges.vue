<script setup lang="ts">
import ChangeSign from '../ui/ChangeSign.vue'
import Icon from '../ui/Icon.vue'
import type { ChangeNote } from '../../lib/publicationText'
import { methodInkClass } from '../../lib/format'
import { t } from '../../i18n'

// Requests that changed since the page was published; behind without notes means the
// page differs in ways a request list cannot show.
defineProps<{ notes: ChangeNote[]; behind: boolean }>()
</script>

<template>
  <section>
    <div v-for="(row, at) in notes" :key="at" class="change">
      <ChangeSign :sign="row.sign" :tone="row.tone" class="change-sign" />
      <span v-if="row.method" class="change-method" :class="methodInkClass(row.method)">{{ row.method }}</span>
      <span class="change-name">{{ row.name }}</span>
      <span class="change-what" :title="row.what">{{ row.what }}</span>
    </div>
    <div v-if="!notes.length && !behind" class="quiet ok">
      <Icon name="Check" :size="12" class="mark-ok" />{{ t('publications.noChanges') }}
    </div>
    <div v-else-if="!notes.length" class="quiet">
      <Icon name="TriangleAlert" :size="12" class="mark-warn" />{{ t('publications.changesPending') }}
    </div>
  </section>
</template>

<style scoped>
@reference "../../style.css";

.change {
  @apply flex items-baseline;
  height: 2.125rem;
  line-height: 2.125rem;
  margin: 0 -0.625rem;
  padding: 0 0.625rem;
  gap: 0.625rem;
  border-radius: 0.5rem;
}

.change:hover {
  background: var(--bg-hover);
}

.change-sign {
  align-self: center;
}

.change-method {
  @apply flex-none;
  width: 3rem;
  font-family: var(--mono);
  font-size: var(--text-12);
  font-weight: 550;
}

.change-name {
  @apply min-w-0 truncate;
  flex: 1 1 5rem;
}

.change-what {
  @apply min-w-0 truncate text-text-tertiary;
  flex: 0 1 auto;
  font-size: var(--text-13);
}

.quiet {
  @apply flex items-center text-text-tertiary;
  height: 2.125rem;
  gap: 0.5rem;
}

.quiet.ok {
  @apply text-text-secondary;
}

.mark-ok {
  @apply flex-none text-green;
}

.mark-warn {
  @apply flex-none text-orange;
}
</style>
