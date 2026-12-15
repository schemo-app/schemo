<script setup lang="ts">
import { computed } from 'vue'
import Confirm from '../ui/Confirm.vue'
import { useShownWhileOpen } from '../../composables/useShownWhileOpen'
import { usePublicationsStore } from '../../stores/publications'
import { useCollectionsStore } from '../../stores/collections'
import { pageName } from '../../lib/publicationText'
import { t } from '../../i18n'

// The page carries only a slug, so the name comes from the tree.
const publications = usePublicationsStore()
const collections = useCollectionsStore()

const open = computed(() => publications.asking !== '')

const page = computed(() => publications.pages.find((row) => row.collectionId === publications.asking) ?? null)

const name = computed(() => {
  if (!publications.asking) return ''
  return pageName(collections.tree, publications.asking, page.value?.slug)
})

// The row carries the address; a page asked about from the collection's own popover is the one the
// preview holds, and that is where the address is read when the list has not been loaded.
const url = computed(() => {
  if (publications.collection === publications.asking && publications.preview?.publication) {
    return publications.preview.publication.url ?? ''
  }
  return page.value?.url ?? publications.markOf(publications.asking)?.page?.url ?? ''
})

const shown = useShownWhileOpen(open, () => ({ name: name.value, url: url.value }))
</script>

<template>
  <Confirm
    :open
    :title="t('publications.unpublishQuestion', { name: shown.name })"
    :description="t('publications.unpublishBody', { url: shown.url })"
    :action="t('publications.unpublish')"
    @close="publications.cancelUnpublish()"
    @confirm="publications.confirmUnpublish()"
  />
</template>
