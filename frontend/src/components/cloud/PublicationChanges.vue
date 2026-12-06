<script setup lang="ts">
import Icon from '../ui/Icon.vue'
import PublicationHead from './PublicationHead.vue'
import PublicationChangeRows from './PublicationChangeRows.vue'
import type { ChangeNote } from '../../lib/publicationText'
import { t } from '../../i18n'

// Requests that changed since the page was published; behind without notes means the
// page differs in ways a request list cannot show.
defineProps<{ notes: ChangeNote[]; behind: boolean }>()
</script>

<template>
  <section class="pane">
    <PublicationHead :title="t('publications.changes')">
      <span v-if="notes.length" class="head-warn">· {{ t('publications.notOnPage', { n: notes.length }) }}</span>
    </PublicationHead>
    <PublicationChangeRows :notes="notes" />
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

.head-warn {
  @apply text-orange;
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
