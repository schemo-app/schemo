<script setup lang="ts">
import { computed, ref, useTemplateRef, watch } from 'vue'
import { findCollection, findNode } from '../../lib/collectionTree'
import { useCollectionsStore } from '../../stores/collections'
import { useDeferredWrite } from '../../composables/useDeferredWrite'
import { type MessageKey, t } from '../../i18n'
import { missingDescriptionSections } from '../../lib/descriptionSections'
import DocEditor from '../ui/DocEditor.vue'

// The caller keys this by row, so a pending write flushes to the row it was typed for.
const { id, emptyKey, startEditing = false, suggestSections = false, toolbar = null } = defineProps<{
  id: string
  emptyKey: MessageKey
  startEditing?: boolean
  suggestSections?: boolean
  toolbar?: HTMLElement | null
}>()

const collections = useCollectionsStore()

const stored = computed(
  () => (findCollection(collections.tree, id) ?? findNode(collections.tree, id))?.description ?? ''
)

const draft = ref('')
const suggestions = computed(() => suggestSections
  ? missingDescriptionSections(draft.value).map(section => ({ title: t(section.title), text: t(section.text) }))
  : [],
)
const field = useTemplateRef<{ setText(text: string): void }>('field')
const { dirty, touch, flush: commit, cancel } = useDeferredWrite(() =>
  collections.setDescription(id, draft.value.trim())
)

// What the tree answers while nobody is typing: the editor mid-keystroke holds its own text, so an
// answer older than the typing is left where it is.
watch(
  stored,
  (text) => {
    // The saved text is trimmed; the space or line just typed at the end of the draft is not lost.
    if (dirty.value || draft.value.trim() === text) return
    draft.value = text
  },
  { immediate: true }
)

// Escape puts the text back to what the tree holds, and nothing travels — the editor owns its own
// body, so it is told what to draw again.
function discard() {
  cancel()
  draft.value = stored.value
  field.value?.setText(draft.value)
}
</script>

<template>
  <DocEditor
    ref="field"
    v-model="draft"
    :empty-text="t(emptyKey)"
    :hint="t('request.docs.hintSaved')"
    :start-editing="startEditing"
    :suggestions="suggestions"
    :toolbar
    @update:model-value="touch()"
    @commit="commit"
    @cancel="discard"
  />
</template>
