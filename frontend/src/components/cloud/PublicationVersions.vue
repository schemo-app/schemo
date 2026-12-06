<script setup lang="ts">
import Spinner from '../ui/Spinner.vue'
import PublicationHead from './PublicationHead.vue'
import type { PublicationVersion } from '../../../bindings/schemo/internal/domain'
import { momentText } from '../../lib/publicationText'
import { versionNote } from '../../lib/publicationStats'
import { t } from '../../i18n'

// Published versions of a page; any but the one on the page can be restored by an editor.
defineProps<{
  versions: PublicationVersion[]
  revision?: number
  loaded: boolean
  loading: boolean
  editable: boolean
  disabled: boolean
  restoring: number
}>()
defineEmits<{ restore: [revision: number]; retry: [] }>()
</script>

<template>
  <section class="pane">
    <PublicationHead :title="t('publications.versions')" :hint="t('publications.versionsHint')">
      <span v-if="versions.length">· {{ versions.length }}</span>
    </PublicationHead>
    <Spinner v-if="loading && !loaded" class="text-accent" />
    <div v-for="version in versions" :key="version.revision" class="version">
      <span class="version-number">v{{ version.revision }}</span>
      <span class="version-text" data-fit-title>{{ momentText(version.publishedAt) }}<span class="version-note"> · {{ versionNote(version) }}</span></span>
      <span v-if="version.revision === revision" class="version-current">{{ t('publications.onPage') }}</span>
      <button v-else-if="editable" type="button" class="link" :disabled="disabled" @click="$emit('restore', version.revision)">
        {{ t(restoring === version.revision ? 'publications.restoring' : 'publications.restore') }}
      </button>
    </div>
    <button v-if="!loaded && !loading" type="button" class="link retry" @click="$emit('retry')">
      {{ t('publications.retryDetails') }}
    </button>
  </section>
</template>

<style scoped>
@reference "../../style.css";

.version {
  @apply flex items-baseline;
  height: 2.125rem;
  line-height: 2.125rem;
  margin: 0 -0.625rem;
  padding: 0 0.625rem;
  gap: 0.75rem;
  border-radius: 0.5rem;
}

.version:hover {
  background: var(--bg-hover);
}

.version-number {
  @apply flex-none text-text-secondary;
  width: 1.625rem;
  font-family: var(--mono);
  font-size: var(--text-12);
  font-weight: 600;
}

.version-text {
  @apply flex-1 min-w-0 fade-end;
}

.version-note {
  @apply text-text-tertiary;
}

.version-current {
  @apply flex-none text-text-tertiary;
  font-size: var(--text-13);
}

.link {
  @apply flex-none border-0 bg-transparent p-0 cursor-pointer whitespace-nowrap text-accent;
  font: inherit;
  font-size: var(--text-13);
}

.link.retry {
  align-self: flex-start;
  margin-top: 0.5rem;
}

button:disabled {
  @apply cursor-default opacity-45;
}
</style>
