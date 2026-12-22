<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { refAutoReset } from '@vueuse/core'
import { SECRET_MASK } from '../../lib/layout'
import NoMatches from '../ui/NoMatches.vue'
import SearchField from '../ui/SearchField.vue'
import VariableRow from './VariableRow.vue'
import RowCreate from '../ui/RowCreate.vue'
import BulkRowsEditor from '../request/BulkRowsEditor.vue'
import { useEnvironmentsStore } from '../../stores/environments'
import { VariableKind, type Row, type Variable } from '../../../bindings/schemo/internal/domain'
import { useSheetNotice } from '../../composables/useSheetNotice'
import { useVariableCells } from '../../composables/useVariableCells'
import { useVariablesText } from '../../composables/useVariablesText'
import { isVariableName } from '../../lib/vars'
import { t } from '../../i18n'

// One set of variables: an environment's own (for every collection) or the globals.
const { envId, locked, textMode } = defineProps<{ envId: string | null; locked: boolean; textMode: boolean }>()

const environments = useEnvironmentsStore()
let closed = false
const { setNotice, clearNotice, withNotice } = useSheetNotice()

const vars = computed(() => environments.varsOf(envId))
const title = computed(() => {
  const named = vars.value.filter((variable) => variable.name).length
  return t('environments.variables') + (named ? ` · ${named}` : '')
})

const SEARCH_FROM = 9
const query = ref('')
const searchable = computed(() => vars.value.length >= SEARCH_FROM)
const shown = computed(() => {
  const needle = query.value.trim().toLowerCase()
  if (!searchable.value || !needle) return vars.value
  return vars.value.filter((v) =>
    v.name.toLowerCase().includes(needle) || (!isSecret(v) && (v.value ?? '').toLowerCase().includes(needle))
  )
})

watch(() => envId, () => {
  query.value = ''
  clearNotice()
})

const isSecret = (v: Variable) => v.kind === VariableKind.VariableSecret
const isRevealed = (v: Variable) => environments.isRevealed(v.id)

function displayValue(v: Variable): string {
  if (!isSecret(v)) return v.value ?? ''
  if (isRevealed(v)) return environments.effectiveValue(v)
  return v.hasValue ? SECRET_MASK : ''
}

const editor = useVariableCells({
  rows: () => shown.value.map(variable => ({ scope: envId, variable })),
  vars: environments.varsOf,
  locked: () => locked,
  save: environments.updateVar,
})

const flashId = refAutoReset<string | null>(null, 1200)

// The sheet may open on one name: scroll to it and mark it.
watch(
  () => environments.sheetFocus,
  (focus) => {
    if (!focus?.varName) return
    const wanted = environments.takeFocus()
    if (!wanted) return
    if (wanted.envId !== envId) environments.editEnv(wanted.envId)
    void nextTick(() => {
      const found = environments.varsOf(wanted.envId).find((v) => v.name === wanted.varName)
      if (!found) return
      document.getElementById('var-' + found.id)?.scrollIntoView({ block: 'center' })
      flashId.value = found.id
    })
  },
  { immediate: true }
)

async function addVar(name: string, value: string): Promise<boolean> {
  if (locked || !name.trim()) return false
  const scope = envId
  query.value = ''
  return withNotice(async () => {
    const id = await environments.addVar(scope, name, value)
    const created = vars.value.find(variable => variable.id === id)
    if (created && !closed && envId === scope) void editor.start(created, 'value', scope)
  })
}

function patchVariable(variable: Variable, patch: Partial<Variable>) {
  if (!locked) void withNotice(() => environments.updateVar(envId, variable.id, patch))
}

function removeVar(variable: Variable) {
  if (!locked) void withNotice(() => environments.removeVar(envId, variable.id))
}

// Text mode: one line per variable.
const textRows = computed<Row[]>(() =>
  vars.value.map((v) => ({ id: v.id, name: v.name, value: displayValue(v), enabled: v.enabled }))
)

const asText = useVariablesText({
  scope: () => envId,
  vars: environments.varsOf,
  shown: displayValue,
  save: environments.saveScope,
  readSecret: environments.valueForEdit,
  refuse: setNotice,
  accept: clearNotice,
  attempt: withNotice,
})

watch(() => [textMode, envId], () => {
  asText.leave()
  editor.cancel()
}, { flush: 'sync' })
onBeforeUnmount(() => {
  closed = true
  asText.leave()
})

defineExpose({ cancelTop: editor.cancelTop })
</script>

<template>
  <div class="variables">
    <div class="section-head">
      <span class="section-title">{{ title }}</span>
      <SearchField
        v-if="searchable && !textMode"
        v-model="query"
        look="panel"
        class="search"
        :label="t('environments.search')"
        :placeholder="t('common.find')"
      />
    </div>

    <BulkRowsEditor v-if="textMode" :key="envId ?? ''" :rows="textRows" :readonly="locked" @apply="!locked && asText.apply($event)" />

    <div v-else>
      <div class="grid head">
        <span></span>
        <span>{{ t('environments.nameColumn') }}</span>
        <span class="value-head">{{ t('environments.value') }}</span>
      </div>

      <VariableRow
        v-for="variable in shown"
        :id="'var-' + variable.id"
        :key="variable.id"
        :variable
        :scope="envId"
        :editor
        :locked
        :class="{ flash: flashId === variable.id }"
        @patch="patchVariable(variable, $event)"
        @remove="removeVar(variable)"
      />

      <NoMatches v-if="query.trim() && !shown.length" v-model="query" class="nothing" />

      <RowCreate
        v-if="!locked"
        :key="envId ?? ''"
        :create="addVar"
        :name-placeholder="t('environments.nameColumn')"
        :value-placeholder="t('environments.value')"
        :validate-name="name => isVariableName(name) ? '' : t('environments.nameInvalid')"
        @invalid="setNotice"
      />
      <p v-else-if="!vars.length" class="nothing">{{ t('environments.noVariables') }}</p>
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.variables {
  @apply flex flex-col gap-2;
  /* The value runs across the column the collection page gives to scopes, so both tables line up. */
  --row-columns: 28px minmax(120px, 0.8fr) minmax(0, 1.4fr) 140px 76px;
  --value-span: 3 / 5;
}

.section-head {
  @apply flex items-center gap-3 h-8;
}

.section-title {
  @apply flex-1 min-w-0 section-label;
}

.search {
  width: 220px;
}

.grid {
  display: grid;
  grid-template-columns: var(--row-columns);
  align-items: center;
}

.head {
  height: 28px;
  font-size: var(--text-12);
  color: var(--text-tertiary);
}

.value-head {
  grid-column: var(--value-span);
}

.flash {
  box-shadow: inset 0 0 0 2px var(--accent);
}

.nothing {
  @apply m-0 text-13 text-text-tertiary;
  padding: 10px 0;
}
</style>
