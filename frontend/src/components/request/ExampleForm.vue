<script setup lang="ts">
import { computed, nextTick, onMounted, ref, useTemplateRef } from 'vue'
import Icon from '../ui/Icon.vue'
import IconButton from '../ui/IconButton.vue'
import Segment from '../ui/Segment.vue'
import SchemaFields from './SchemaFields.vue'
import TextEditor from '../ui/TextEditor.vue'
import KvRow from './KvRow.vue'
import RowCreate from '../ui/RowCreate.vue'
import { statusBadgeClass } from '../../lib/format'
import { tryParseJson } from '../../lib/json'
import { responseParser } from '../../lib/responseFormat'
import { viewerLanguage } from '../../lib/viewerLanguage'
import { useRowOrder } from '../../composables/useRowOrder'
import { useIndent } from '../../composables/useIndent'
import { callOrToast } from '../../lib/calls'
import { Drafts } from '../../../bindings/schemo/internal/request'
import { formatBytes, t } from '../../i18n'
import { BodyKind, type Protocol, type ResponseExample } from '../../../bindings/schemo/internal/domain'
import { protocolOf } from '../../lib/protocol'
import { telling } from '../../lib/schema'

// The caller remounts this per example, so the rows are seeded once.
const { example, protocol, fresh = false } = defineProps<{
  example: ResponseExample
  protocol?: Protocol
  /** A new example: the name is the first thing to write, so the caret starts in it. */
  fresh?: boolean
}>()

const emit = defineEmits<{
  (e: 'patch', fields: Partial<ResponseExample>): void
  (e: 'remove'): void
}>()

const pane = defineModel<'body' | 'headers' | 'fields'>('pane', { required: true })
const rpcStatus = computed(() => protocolOf(protocol).status === 'grpc')
const statusValue = computed(() => rpcStatus.value ? example.status ?? '' : example.status || '')

const nameEl = useTemplateRef<HTMLInputElement>('nameEl')

onMounted(() => {
  if (!fresh) return
  nameEl.value?.focus()
  nameEl.value?.select()
})

function setStatus(input: HTMLInputElement) {
  const digits = input.value.replace(/\D/g, '').slice(0, 3)
  input.value = digits
  emit('patch', { status: digits ? Number(digits) : 0 })
}

const validJson = computed(() => tryParseJson(example.body ?? '').ok)
const bodyInfo = computed(() => {
  const body = example.body ?? ''
  if (!body.trim()) return { text: '', bad: false, format: false }
  if (bodyLanguage.value === 'json' && !validJson.value) return { text: t('request.examples.bodyBad'), bad: true, format: false }
  const size = formatBytes(new TextEncoder().encode(body).length)
  return { text: validJson.value ? t('request.examples.bodyJson', { size }) : size, bad: false, format: validJson.value }
})

// Go lays the text out: a number keeps its digits and the editor's own indent is the one used.
const { indent } = useIndent()

async function formatBody() {
  const body = example.body ?? ''
  const next = await callOrToast(
    Drafts.FormatBody(BodyKind.BodyJSON, body, indent.value),
    'request.editFailed'
  )
  if (next === undefined || next === body || example.body !== body) return
  emit('patch', { body: next })
}

// The grammar of the body being written, asked of the example's own content type — the same question
// the answer is read with.
const bodyLanguage = computed(() => {
  const type = (example.headers ?? []).find((header) => header.name.toLowerCase() === 'content-type')?.value ?? ''
  if (responseParser(type, null) === 'json-stringify') return 'json'
  return viewerLanguage(type, example.body ?? '', validJson.value)
})

// The headers, as the kv table edits them: rows with an id of their own so a drag has something to
// hold. The list is the table's while the example is open, and every change is written through.
let seq = 0
const rows = ref<{ id: string; name: string; value: string }[]>(
  (example.headers ?? []).map((header) => ({ id: `h${seq++}`, name: header.name, value: header.value }))
)

// What the API description says of the status and of its body: shown beside the body, not in it.
// Fields that only name what the example shows are left to the example; the tab appears when the
// description says something about the answer or about one of its fields.
const fields = computed(() => telling(example.fields ?? []))
const documented = computed(() => !!example.description || fields.value.length > 0)

const panes = computed(() => [
  { value: 'body', label: t('request.chips.body') },
  { value: 'headers', label: t('request.chips.headers'), count: rows.value.length },
  ...(documented.value ? [{ value: 'fields', label: t('request.schema.fields'), count: fields.value.length }] : []),
])

function writeHeaders() {
  emit('patch', { headers: rows.value.map(({ name, value }) => ({ name, value })) })
}

const table = useTemplateRef<HTMLElement>('headerTable')
const { press, states } = useRowOrder({
  rows: () => rows.value,
  table,
  move: async (id, position) => {
    const from = rows.value.findIndex((row) => row.id === id)
    if (from < 0 || from === position) return
    const [row] = rows.value.splice(from, 1)
    rows.value.splice(position, 0, row)
    writeHeaders()
  },
})

function renameHeader(index: number, name: string) {
  rows.value[index].name = name
  writeHeaders()
}

function valueHeader(index: number, value: string) {
  rows.value[index].value = value
  writeHeaders()
}

function removeHeader(index: number) {
  rows.value.splice(index, 1)
  writeHeaders()
}

async function addHeader(name: string, value: string): Promise<boolean> {
  name = name.trim()
  if (!name) return false
  const id = `h${seq++}`
  rows.value.push({ id, name, value })
  writeHeaders()
  await nextTick()
  table.value?.querySelector<HTMLInputElement>(`[data-value-row="${id}"]`)?.focus()
  return true
}
</script>

<template>
  <div class="example-form">
    <div class="example-toolbar">
      <div class="example-picker">
        <input
          class="example-status"
          :class="statusBadgeClass(example.status ?? 0, { protocol, answered: statusValue !== '' })"
          :value="statusValue"
          :aria-label="t('request.examples.statusTitle')"
          :title="t('request.examples.statusTitle')"
          inputmode="numeric"
          spellcheck="false"
          autocorrect="off"
          autocapitalize="off"
          placeholder="000"
          @input="setStatus($event.target as HTMLInputElement)"
        />
        <span class="example-name">
          <span aria-hidden="true">{{ example.name || t('request.examples.namePlaceholder') }}</span>
          <input
            ref="nameEl"
            :value="example.name"
            :aria-label="t('request.examples.namePlaceholder')"
            :placeholder="t('request.examples.namePlaceholder')"
            :title="example.name"
            spellcheck="false"
            autocorrect="off"
            autocapitalize="off"
            @input="emit('patch', { name: ($event.target as HTMLInputElement).value })"
          />
        </span>
        <slot />
      </div>
      <Segment
        class="example-panes"
        variant="toolbar"
        size="xs"
        :grow="false"
        :options="panes"
        :value="pane"
        @pick="pane = $event as 'body' | 'headers' | 'fields'"
      />
      <div class="example-tools">
        <template v-if="pane === 'body'">
          <span v-if="bodyInfo.text" class="example-info" :class="{ bad: bodyInfo.bad }" :title="bodyInfo.text">
            {{ bodyInfo.text }}
          </span>
          <IconButton
            v-if="bodyInfo.format"
            variant="bare"
            size="bar"
            :hint="t('request.examples.format')"
            :aria-label="t('request.examples.format')"
            @click="formatBody"
          >
            <Icon name="AlignLeft" :size="16" />
          </IconButton>
        </template>
        <IconButton
          variant="danger"
          size="bar"
          :hint="t('request.examples.deleteTitle')"
          :aria-label="t('request.examples.deleteTitle')"
          @click="emit('remove')"
        >
          <Icon name="Trash2" :size="16" />
        </IconButton>
      </div>
    </div>

    <SchemaFields
      v-if="pane === 'fields' && documented"
      :fields="fields"
      :lead="example.description ?? ''"
    />
    <div v-else-if="pane === 'body' || pane === 'fields'" class="example-body">
      <TextEditor
        :model-value="example.body ?? ''"
        :language="bodyLanguage"
        :placeholder="example.status === 204 ? t('request.schema.noContent') : '{ &quot;id&quot;: 1 }'"
        :label="t('request.chips.body')"
        @update:model-value="emit('patch', { body: $event })"
      />
    </div>
    <div v-else ref="headerTable" class="kv example-headers">
      <KvRow
        v-for="(row, i) in rows"
        :key="row.id"
        :enabled="true"
        :checkable="false"
        :name="row.name"
        :row-id="row.id"
        :name-placeholder="t('request.examples.columnName')"
        :class="states[i]?.class"
        :style="states[i]?.style"
        grabbable
        @rename="renameHeader(i, $event)"
        @remove="removeHeader(i)"
        @grab="press($event, row.id, i)"
      >
        <input
          class="kv-input mono"
          :data-value-row="row.id"
          :value="row.value"
          :placeholder="t('request.examples.columnValue')"
          spellcheck="false"
          autocorrect="off"
          autocapitalize="off"
          @input="valueHeader(i, ($event.target as HTMLInputElement).value)"
        />
      </KvRow>
      <RowCreate
        class="kv-row kv-add mono"
        :create="addHeader"
        :name-placeholder="t('request.examples.columnName')"
        :value-placeholder="t('request.examples.columnValue')"
      />
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.example-form {
  @apply flex flex-1 flex-col min-h-0 min-w-0;
  container-type: inline-size;
}

.example-toolbar {
  @apply flex flex-none items-center min-w-0 border-b border-border;
  min-height: 2.625rem;
  gap: 0.625rem;
  padding: 0.375rem 0.75rem 0.375rem 1rem;
}

.example-picker {
  @apply flex items-center min-w-0 rounded-md;
  height: 1.75rem;
  gap: 0.125rem;
  padding: 0 0.1875rem;
  box-shadow: inset 0 0 0 1px var(--border);
}

.example-status,
.example-name input {
  @apply h-[1.375rem] min-w-0 rounded-sm border-0 outline-none;
}

.example-status {
  @apply flex-none w-9 text-center text-12 font-mono font-semibold p-0;
}

.example-status.neutral {
  background: var(--chip);
  color: var(--text-secondary);
}

.example-status:focus,
.example-name input:focus {
  box-shadow: 0 0 0 1px var(--accent);
}

.example-name {
  @apply inline-grid items-center min-w-0 font-medium;
  max-width: 17.5rem;
}

.example-name > * {
  grid-area: 1 / 1;
  padding: 0 0.375rem;
}

.example-name span {
  @apply invisible overflow-hidden whitespace-pre;
}

.example-name input {
  @apply w-0 min-w-full bg-transparent text-text;
  font: inherit;
}

.example-name input:focus {
  background: var(--bg);
}

.example-panes {
  @apply flex-none;
}

.example-tools {
  @apply flex items-center min-w-0 gap-0.5 ms-auto;
}

.example-info {
  @apply truncate text-12 text-text-tertiary;
  padding: 0 0.25rem;
}

.example-info.bad {
  color: var(--red-text);
}

.example-body {
  @apply flex flex-1 min-h-0;
  padding: 0.5rem 0.9375rem 0;
}

.example-headers {
  @apply flex-1 min-h-0 overflow-auto;
  padding: 0.375rem 0.75rem 1rem;
  --row-columns: 1rem minmax(0, min(13.75rem, 38%)) minmax(0, 1fr) 1.75rem;
  --create-row-height: 2.125rem;
  --create-cell-padding: 0 0.5rem;
}

.example-headers .kv-row {
  grid-template-columns: 1rem minmax(0, min(13.75rem, 38%)) minmax(0, 1fr) 1.75rem;
}

@container (max-width: 31rem) {
  .example-toolbar {
    gap: 0.375rem;
    padding-inline: 0.625rem;
  }

  .example-picker {
    flex: 1;
  }

  .example-info {
    display: none;
  }
}
</style>
