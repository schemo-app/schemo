<script setup lang="ts">
import { computed, nextTick, ref, useTemplateRef, watch } from 'vue'
import { DropdownMenuRoot, DropdownMenuTrigger } from 'reka-ui'
import Button from '../ui/Button.vue'
import ColorSwatches from '../ui/ColorSwatches.vue'
import Icon from '../ui/Icon.vue'
import IconButton from '../ui/IconButton.vue'
import ManagerHeader from '../ui/ManagerHeader.vue'
import DropdownMenuContent from '../ui/DropdownMenuContent.vue'
import DropdownMenuItem from '../ui/DropdownMenuItem.vue'
import DropdownMenuSeparator from '../ui/DropdownMenuSeparator.vue'
import DropdownMenuSubmenu from '../ui/DropdownMenuSubmenu.vue'
import VariablesTable from './VariablesTable.vue'
import { ENVIRONMENT_COLORS, ENVIRONMENT_TINTS, dotOf } from '../../lib/environmentPalette'
import { useColorLabels } from '../../composables/useColorLabels'
import { useEnvironmentsStore } from '../../stores/environments'
import { useWorkspacesStore } from '../../stores/workspaces'
import { useNameField } from '../../composables/useNameField'
import { useSheetNotice } from '../../composables/useSheetNotice'
import { t } from '../../i18n'
import { isComposing } from '../../lib/keys'

// Laid out like a workspace's page: the name and the colour as a form, the variables under them, and
// the way to delete it at the foot. The globals have no name or colour of their own, only variables.
const emit = defineEmits<{ (e: 'merge', into: string): void; (e: 'delete'): void; (e: 'close'): void }>()

const environments = useEnvironmentsStore()
const workspaces = useWorkspacesStore()
const { notice, withNotice } = useSheetNotice()
const colorLabels = useColorLabels('environments', ENVIRONMENT_COLORS)

const env = computed(() => environments.envOf(environments.editedEnvId))
const readonly = computed(() => Boolean(env.value?.readonly))
// Read-only guards the values; the name and the colour stay the workspace's to change.
const locked = computed(() => readonly.value || !workspaces.canWrite)
const isActive = computed(() => env.value !== null && env.value.id === environments.activeId)
const mergeTargets = computed(() =>
  environments.environments.filter((one) => one.id !== env.value?.id && !one.readonly)
)

const textMode = ref(false)

const nameInput = useTemplateRef<HTMLInputElement>('nameInput')
const { name, invalid, show, commit, revert } = useNameField({
  input: nameInput,
  target: () => env.value,
  save: (id, wanted) => environments.updateEnv(id, { name: wanted }),
})

watch(
  () => [env.value?.id, env.value?.name],
  () => show(env.value?.name ?? ''),
  { immediate: true }
)

// A new environment opens with its name selected, ready to be typed over.
watch(
  () => environments.renaming,
  (id) => {
    if (!id || id !== env.value?.id) return
    environments.renaming = null
    void nextTick(() => nameInput.value?.select())
  },
  { immediate: true, flush: 'post' }
)

function cancelName() {
  revert()
  nameInput.value?.blur()
}

function use() {
  if (env.value) void withNotice(() => environments.setActive(env.value!.id))
}

function pickColor(color: string) {
  if (env.value) void withNotice(() => environments.updateEnv(env.value!.id, { color }))
}

function toggleReadonly() {
  if (env.value) void withNotice(() => environments.updateEnv(env.value!.id, { readonly: !readonly.value }))
}

function duplicate() {
  if (env.value) void withNotice(() => environments.duplicateEnv(env.value!.id))
}

const importFile = () => void withNotice(() => environments.importFile(environments.editedEnvId))
const exportFile = () => void withNotice(() => environments.exportFile(environments.editedEnvId))

const table = useTemplateRef<InstanceType<typeof VariablesTable>>('table')

function cancelTop(): boolean {
  return table.value?.cancelTop() ?? false
}

defineExpose({ cancelTop })
</script>

<template>
  <div class="pane">
    <ManagerHeader :title="env?.name ?? t('environments.globals')" @close="emit('close')">
      <template #actions>
        <span v-if="isActive" class="badge" :title="t('environments.useHint')">
          <Icon name="Check" :size="14" />{{ t('environments.inUse') }}
        </span>
        <span v-if="readonly" class="badge quiet" :title="t('environments.readonlyHint')">
          <Icon name="Lock" :size="14" />{{ t('environments.readonly') }}
        </span>
        <button v-if="env && !isActive" type="button" class="use" :title="t('environments.useHint')" @click="use">
          {{ t('environments.use') }}
        </button>

        <IconButton
          size="bar"
          :class="{ on: textMode }"
          :hint="t('environments.textMode')"
          :aria-label="t('environments.textMode')"
          :aria-pressed="textMode"
          @click="textMode = !textMode"
        >
          <Icon name="AlignLeft" :size="14" />
        </IconButton>

        <DropdownMenuRoot>
          <DropdownMenuTrigger as-child>
            <IconButton size="bar" :hint="t('common.options')" :aria-label="t('common.options')"><Icon name="Ellipsis" :size="14" /></IconButton>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <template v-if="env">
              <DropdownMenuItem :disabled="!workspaces.canWrite" @select="duplicate">{{ t('environments.duplicate') }}</DropdownMenuItem>
              <DropdownMenuSubmenu v-if="!locked && mergeTargets.length" :label="t('environments.mergeWith')">
                <DropdownMenuItem v-for="target in mergeTargets" :key="target.id" @select="emit('merge', target.id)">
                  <span class="dot" :style="{ background: dotOf(target.color ?? '') }"></span>
                  <span class="cap-line">{{ target.name }}</span>
                </DropdownMenuItem>
              </DropdownMenuSubmenu>
              <DropdownMenuSeparator />
            </template>
            <DropdownMenuItem v-if="!locked" @select="importFile">{{ t('environments.importFile') }}</DropdownMenuItem>
            <DropdownMenuItem @select="exportFile">{{ t('environments.exportFile') }}</DropdownMenuItem>
            <template v-if="env && workspaces.canWrite">
              <DropdownMenuSeparator />
              <DropdownMenuItem @select="toggleReadonly">
                {{ readonly ? t('environments.allowChanges') : t('environments.readonly') }}
              </DropdownMenuItem>
            </template>
          </DropdownMenuContent>
        </DropdownMenuRoot>
      </template>
    </ManagerHeader>

    <div class="pane-body">
      <div v-if="env" class="pair">
        <label class="field">
          <span class="field-label">{{ t('environments.nameLabel') }}</span>
          <input
            ref="nameInput"
            v-model="name"
            class="input"
            :class="{ invalid }"
            maxlength="40"
            spellcheck="false"
            autocorrect="off"
            autocapitalize="off"
            :placeholder="t('environments.namePlaceholder')"
            :disabled="!workspaces.canWrite"
            @keydown.enter="!isComposing($event) && commit()"
            @keydown.esc.stop.prevent="cancelName"
            @blur="commit"
          />
        </label>

        <div class="field tight">
          <span class="field-label">{{ t('environments.colorLabel') }}</span>
          <ColorSwatches
            :value="env.color ?? ''"
            :colors="ENVIRONMENT_COLORS"
            :tints="ENVIRONMENT_TINTS"
            :labels="colorLabels"
            ground="var(--glass-sheet)"
            :disabled="!workspaces.canWrite"
            @pick="pickColor"
          />
        </div>
      </div>

      <VariablesTable ref="table" :env-id="environments.editedEnvId" :locked :text-mode />
    </div>

    <div class="foot">
      <span class="foot-note" :class="{ bad: notice }">
        {{ notice || t(env ? 'environments.deleteNote' : 'environments.globalsNote') }}
      </span>
      <Button v-if="env && workspaces.canWrite" variant="danger" size="field" @click="emit('delete')">
        {{ t('environments.deleteEnv') }}
      </Button>
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.pane {
  @apply flex-1 min-w-0 flex flex-col min-h-0;
}

.dot {
  @apply flex-none rounded-full;
  width: 0.4375rem;
  height: 0.4375rem;
  margin: 0 0.1875rem;
}

.badge {
  @apply flex items-center gap-1.5 text-12 text-text-secondary;
  padding: 0 6px;
}

.badge.quiet {
  @apply text-text-tertiary;
  padding: 0 4px;
}

.use {
  @apply flex-none h-7 px-3 rounded-[0.4375rem] cursor-pointer border-0 text-text text-12;
  font-family: inherit;
  background: var(--chip);
}

.use:hover {
  @apply bg-bg-hover;
}

.manager-head :deep(.on) {
  @apply text-accent;
  background: var(--accent-soft);
}

.pane-body {
  @apply flex-1 min-h-0 overflow-y-auto flex flex-col;
  gap: 22px;
  padding: 18px 24px 24px;
}

.pair {
  @apply flex items-start;
  gap: 24px;
}

.field {
  @apply flex flex-col gap-2 min-w-0 flex-1;
}

.field.tight {
  @apply flex-none;
}

.field-label {
  @apply section-label;
}

.input {
  @apply w-full h-8 px-2.5 rounded-lg text-13 text-text outline-none;
  font-family: inherit;
  background: var(--bg-panel);
  border: 1px solid var(--border-strong);
}

.input:focus {
  border-color: var(--accent);
  box-shadow: 0 0 0 3px var(--accent-soft);
}

.input.invalid,
.input.invalid:focus {
  border-color: color-mix(in srgb, var(--red) 45%, transparent);
}

.input.invalid:focus {
  box-shadow: 0 0 0 3px var(--red-soft);
}

.input:disabled {
  @apply text-text-secondary;
}

.foot {
  @apply flex-none flex items-center gap-2;
  min-height: 44px;
  padding: 6px 8px 6px 24px;
  border-top: 1px solid var(--border);
}

.foot-note {
  @apply flex-1 min-w-0 text-12 text-text-tertiary;
  line-height: 1.5;
}

.foot-note.bad {
  color: var(--red-text);
}
</style>
