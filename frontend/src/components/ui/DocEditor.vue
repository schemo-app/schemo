<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { useEventListener } from '@vueuse/core'
import EmptyState from './EmptyState.vue'
import DocFormatBar from './DocFormatBar.vue'
import DocLinkBar from './DocLinkBar.vue'
import DocToc from './DocToc.vue'
import Icon from './Icon.vue'
import MarkdownText from './MarkdownText.vue'
import TextEditor from './TextEditor.vue'
import { isCombo } from '../../lib/commands'
import { markdownHeadings } from '../../lib/markdown'
import { useMarkdownEditor, type DocCommand } from '../../composables/useMarkdownEditor'
import { usePlatform } from '../../composables/usePlatform'
import { t } from '../../i18n'

// Local to the editor, not in the shortcut registry; matched by physical key like the rest.
const LINK_COMBO = 'mod+K'

const { modelValue, emptyText, hint = '', startEditing = false, suggestions = [], toolbar = null } = defineProps<{
  modelValue: string
  emptyText: string
  hint?: string
  startEditing?: boolean
  suggestions?: { title: string; text: string }[]
  toolbar?: HTMLElement | null
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', value: string): void
  (e: 'commit'): void
  (e: 'cancel'): void
}>()

const { isMac } = usePlatform()

const rootEl = useTemplateRef<HTMLElement>('rootEl')
const visualEl = useTemplateRef<HTMLElement>('visualEl')
const scrollEl = useTemplateRef<HTMLElement>('scrollEl')

const editing = ref(false)
const mode = ref<'visual' | 'markdown'>('visual')

const empty = computed(() => modelValue.trim() === '')

const headings = computed(() => markdownHeadings(modelValue))

const hasContents = computed(() => headings.value.length >= 3)

// A bar rather than a dialog (DocLinkBar), so the editor keeps its selection while the URL is typed.
const isLinkBarOpen = ref(false)
const linkUrl = ref('https://')

let scrollAfterOpen = false

function addSection(section: { title: string; text: string }) {
  emit('update:modelValue', `${modelValue.trimEnd()}\n\n## ${section.title}\n\n${section.text}\n`.trimStart())
  scrollAfterOpen = true
  start()
}

function scrollToHeading(index: number) {
  const box = scrollEl.value
  if (!box) return
  const found = box.querySelectorAll('h1, h2, h3')[index] as HTMLElement | undefined
  if (!found) return
  const top = found.getBoundingClientRect().top - box.getBoundingClientRect().top + box.scrollTop
  box.scrollTo({ top: top - 20, behavior: 'smooth' })
}

const visual = useMarkdownEditor((text) => emit('update:modelValue', text))
const { standing } = visual
const openMenu = ref<'block' | 'more' | null>(null)

function runCommand(command: DocCommand | 'table') {
  if (command === 'table') {
    const row = (cells: string[]) => `| ${cells.join(' | ')} |`
    visual.insert(
      [
        row([t('request.docs.tableField'), t('request.docs.tableType'), t('request.docs.tableDescription')]),
        row(['---', '---', '---']),
        row(['id', 'number', ' ']),
        '',
      ].join('\n')
    )
  } else {
    visual.run(command, t('request.docs.codeWord'))
  }
  openMenu.value = null
}

// The editor reports changes after a short delay, so leaving must read the text directly.
function flushVisualText() {
  if (!editing.value || mode.value !== 'visual') return
  const text = visual.markdown()
  if (text !== modelValue) emit('update:modelValue', text)
}

function openLink() {
  if (mode.value !== 'visual') return
  linkUrl.value = visual.linkAtCaret() || 'https://'
  isLinkBarOpen.value = true
}

function applyLink() {
  const url = linkUrl.value.trim()
  isLinkBarOpen.value = false
  visual.link(url === 'https://' ? '' : url)
  visual.focus()
}

// The visual editor exists only while visual editing is on.
watch([editing, mode], async () => {
  if (editing.value && mode.value === 'visual') {
    await nextTick()
    if (visualEl.value) await visual.open(visualEl.value, modelValue)
    if (scrollAfterOpen && scrollEl.value) {
      scrollEl.value.scrollTo({ top: scrollEl.value.scrollHeight, behavior: 'smooth' })
      scrollAfterOpen = false
    }
  } else {
    void visual.close()
  }
})

function start() {
  editing.value = true
  mode.value = 'visual'
  isLinkBarOpen.value = false
}

function finishEditing() {
  flushVisualText()
  emit('commit')
  editing.value = false
  isLinkBarOpen.value = false
}

function toggleEditing() {
  if (editing.value) finishEditing()
  else start()
}

function toggleMarkdown() {
  flushVisualText()
  mode.value = mode.value === 'markdown' ? 'visual' : 'markdown'
  isLinkBarOpen.value = false
  openMenu.value = null
}

function onKeydown(event: KeyboardEvent) {
  if (isCombo(LINK_COMBO, event, isMac.value)) {
    event.preventDefault()
    event.stopPropagation()
    openLink()
  }
}

function onWindowMousedown(event: MouseEvent) {
  const target = event.target
  const inside = target instanceof Element && !!rootEl.value?.contains(target)
  if (!inside || !target.closest('.doc-blk, .doc-more')) openMenu.value = null
  if (!inside && editing.value) {
    flushVisualText()
    emit('commit')
  }
}

function onWindowKeydown(event: KeyboardEvent) {
  if (event.key !== 'Escape') return
  if (isLinkBarOpen.value) return
  if (!editing.value) return
  event.preventDefault()
  emit('cancel')
  editing.value = false
  openMenu.value = null
}

useEventListener(window, 'mousedown', onWindowMousedown)
useEventListener(window, 'keydown', onWindowKeydown)

onMounted(() => {
  if (startEditing) start()
})

onBeforeUnmount(() => {
  flushVisualText()
  emit('commit')
  void visual.close()
})

defineExpose({
  /** Replaces the visual editor's text, e.g. after the caller cancelled an edit. */
  setText(text: string) {
    if (editing.value && mode.value === 'visual') visual.setText(text)
  },
})
</script>

<template>
  <div ref="rootEl" class="doc">
    <Teleport :to="toolbar" :disabled="!toolbar">
      <div class="doc-actions">
        <button
          type="button"
          class="pane-toggle doc-mode"
          :class="{ active: editing }"
          :aria-pressed="editing"
          :title="t(editing ? 'request.docs.finishEditing' : 'request.docs.editDescription')"
          :aria-label="t(editing ? 'request.docs.finishEditing' : 'request.docs.editDescription')"
          @click="toggleEditing"
        >
          <Icon name="Pencil" :size="14" />
        </button>
        <button
          v-if="editing"
          type="button"
          class="pane-toggle doc-source"
          :class="{ active: mode === 'markdown' }"
          :aria-pressed="mode === 'markdown'"
          :aria-label="t('request.docs.source')"
          :title="hint ? `${t('request.docs.source')} · ${hint}` : t('request.docs.source')"
          @click="toggleMarkdown"
        >
          <Icon name="FileCode" :size="14" />
        </button>
      </div>
    </Teleport>
    <DocFormatBar
      v-if="editing && mode === 'visual'"
      v-model:open-menu="openMenu"
      :standing
      :link-open="isLinkBarOpen"
      @command="runCommand"
      @link="openLink"
    />


    <DocLinkBar
      v-if="editing && isLinkBarOpen"
      v-model="linkUrl"
      @apply="applyLink"
      @cancel="isLinkBarOpen = false"
    />

    <template v-if="editing">
      <div v-if="mode === 'visual'" ref="scrollEl" class="doc-scroll doc-scroll-visual">
        <div class="doc-content">
          <div ref="visualEl" class="doc-body" @keydown="onKeydown"></div>
        </div>
      </div>
      <TextEditor
        v-else
        class="doc-src"
        language="markdown"
        :placeholder="`# ${t('request.docs.heading1')}`"
        :label="t('request.docs.source')"
        :model-value="modelValue"
        @update:model-value="emit('update:modelValue', $event)"
      />
    </template>

    <template v-else>
      <EmptyState v-if="empty" :title="t('request.docs.emptyTitle')" :text="emptyText">
        <button type="button" class="doc-empty-start" @click="start">
          {{ t('request.docs.write') }}
        </button>
      </EmptyState>
      <div v-else ref="scrollEl" class="doc-scroll">
        <div class="doc-content">
          <div class="doc-body" @dblclick="start">
            <MarkdownText :text="modelValue" />
          </div>
          <DocToc
            v-if="hasContents || suggestions.length"
            :headings
            :suggestions
            @jump="scrollToHeading"
            @add="addSection"
          />
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.doc {
  @apply flex flex-col flex-1 min-h-0;
}

.doc-actions {
  @apply inline-flex flex-none items-center self-end;
  gap: 0.25rem;
}

.doc-scroll {
  @apply flex-1 min-h-0 overflow-auto;
}

.doc-scroll-visual {
  cursor: text;
}

.doc-content {
  container-type: inline-size;
  display: flex;
  gap: 2.5rem;
  padding: 1.5rem 2rem 4rem;
}

.doc-scroll-visual .doc-content {
  padding: 1.5rem 2rem 0;
}

.doc-body {
  flex: 1;
  min-width: 0;
}

.doc-body :deep(.ProseMirror) {
  min-height: 20rem;
  padding-bottom: 7.5rem;
  outline: none;
  white-space: pre-wrap;
  word-wrap: break-word;
}

.doc-src :deep(.cm-content) {
  padding: 1.25rem 0 2.5rem;
}

.doc-src :deep(.cm-line) {
  padding: 0 2rem;
}

.doc-empty-start {
  @apply cursor-pointer border-0 font-semibold;
  height: 2rem;
  padding: 0 0.875rem;
  border-radius: 0.5rem;
  background: var(--accent-fill);
  color: var(--accent-text);
  margin-top: 0.3125rem;
  font-family: inherit;
  font-size: var(--text-13);
}
</style>
