<script setup lang="ts">
import { computed, ref, useTemplateRef, watch } from 'vue'
import ConfirmSheet from '../ui/ConfirmSheet.vue'
import Input from '../ui/Input.vue'
import { useSheetLines } from '../../composables/useSheetLines'
import { useWorkspacesStore } from '../../stores/workspaces'
import { isComposing } from '../../lib/keys'
import { type MessageKey, t } from '../../i18n'

const { leaving = false } = defineProps<{ leaving?: boolean }>()

const emit = defineEmits<{ (e: 'close'): void; (e: 'confirm'): void }>()

const workspaces = useWorkspacesStore()
const { gone, kept } = useSheetLines()

const held = computed(() => (workspaces.edited ? workspaces.countsOf(workspaces.edited.id) : null))

const goneNote = (deletedKey: MessageKey) =>
  t(leaving ? 'workspaces.leaveSheetNote' : deletedKey)

const rows = computed(() => [
  gone(
    t('counts.collections', held.value?.collections ?? 0),
    goneNote('workspaces.deleteSheetCollectionsNote')
  ),
  gone(
    t('counts.environments', held.value?.environments ?? 0),
    goneNote('workspaces.deleteSheetEnvironmentsNote')
  ),
  gone(t('counts.runs', held.value?.runs ?? 0), goneNote('workspaces.deleteSheetRunsNote')),
  kept(t('workspaces.deleteSheetSettings'), t('workspaces.deleteSheetSettingsNote')),
])

// A cloud workspace disappears for everybody, unless this person is only leaving it.
const sub = computed(() => {
  if (leaving) return t('workspaces.leaveSub')
  return t(workspaces.edited?.remoteId ? 'workspaces.deleteSubSynced' : 'workspaces.deleteSub')
})

// Other people lose a team's workspace with it, so its name is typed first.
const asksName = computed(() => !leaving && workspaces.edited?.kind === 'team' && !!workspaces.edited.remoteId)
const typed = ref('')
const field = useTemplateRef<InstanceType<typeof Input>>('field')
watch(field, (input) => input?.focus(), { flush: 'post' })

const confirmed = computed(() => !asksName.value || typed.value.trim() === workspaces.edited?.name.trim())

function onEnter(event: KeyboardEvent) {
  if (!isComposing(event) && confirmed.value) emit('confirm')
}
</script>

<template>
  <ConfirmSheet
    :title="t(leaving ? 'workspaces.leaveTitle' : 'workspaces.deleteTitle')"
    :sub
    :rows
    :action="t(leaving ? 'workspaces.leaveAction' : 'workspaces.removeAction')"
    :action-tone="leaving ? 'accent' : 'danger'"
    :action-disabled="!confirmed"
    @close="emit('close')"
    @confirm="emit('confirm')"
  >
    <label v-if="asksName" class="name">
      {{ t('workspaces.confirmName', { name: workspaces.edited?.name ?? '' }) }}
      <Input ref="field" v-model="typed" spellcheck="false" autocomplete="off" @keydown.enter="onEnter" />
    </label>
  </ConfirmSheet>
</template>

<style scoped>
@reference "../../style.css";

.name {
  @apply flex flex-col text-12 text-text-secondary;
  gap: 0.375rem;
  margin-top: 1rem;
}
</style>
