<script setup lang="ts">
import { computed } from 'vue'
import Icon, { type IconName } from './Icon.vue'
import IconButton from './IconButton.vue'
import type { DocCommand, Standing } from '../../composables/useMarkdownEditor'
import { t, type MessageKey } from '../../i18n'

// The visual editor's toolbar: the block style menu, the marks and lists, and the "more" menu of
// blocks. It works on mousedown with the default prevented, so the editor keeps its selection.
// `standing` is what the caret stands in; `openMenu` is which of the two menus is open.
const { standing, linkOpen } = defineProps<{
  standing: Standing
  linkOpen: boolean
}>()

const openMenu = defineModel<'block' | 'more' | null>('openMenu', { required: true })

const emit = defineEmits<{
  command: [command: DocCommand | 'table']
  link: []
}>()

function toggleMenu(menu: 'block' | 'more') {
  openMenu.value = openMenu.value === menu ? null : menu
}

function run(command: DocCommand | 'table') {
  emit('command', command)
}

const blockLabel = computed(() => {
  const named: Record<string, string> = {
    h1: t('request.docs.heading1'),
    h2: t('request.docs.heading2'),
    h3: t('request.docs.heading3'),
    blockquote: t('request.docs.quote'),
    pre: t('request.docs.pre'),
  }
  return named[standing.block] ?? t('request.docs.text')
})

const blockItems = computed(() => [
  { tag: 'p', label: t('request.docs.text'), style: 'font-size: var(--text-13); font-weight: 400;' },
  { tag: 'h1', label: t('request.docs.heading1'), style: 'font-size: var(--text-17); font-weight: 650;' },
  { tag: 'h2', label: t('request.docs.heading2'), style: 'font-size: var(--text-15); font-weight: 600;' },
  { tag: 'h3', label: t('request.docs.heading3'), style: 'font-size: var(--text-14); font-weight: 600;' },
] as const)

// Anything that is not a heading is ticked as plain text.
const blankBlock = computed(() => (/^(h[1-3])$/.test(standing.block) ? standing.block : 'p'))

// A separator goes before each group; letters stand in for marks without an icon.
interface Tool {
  key: string
  hint: MessageKey
  icon?: IconName
  letter?: string
  active?: () => boolean
  run: () => void
}

const toolGroups: Tool[][] = [
  [
    { key: 'bold', hint: 'request.docs.boldTitle', letter: 'B', active: () => standing.bold, run: () => run('bold') },
    { key: 'italic', hint: 'request.docs.italicTitle', letter: 'I', active: () => standing.italic, run: () => run('italic') },
    { key: 'code', hint: 'request.docs.codeTitle', icon: 'Code', run: () => run('code') },
    { key: 'link', hint: 'request.docs.linkTitle', icon: 'Link', active: () => linkOpen, run: () => emit('link') },
  ],
  [
    { key: 'ul', hint: 'request.docs.ulTitle', icon: 'List', active: () => standing.ul, run: () => run('ul') },
    { key: 'ol', hint: 'request.docs.olTitle', icon: 'ListOrdered', active: () => standing.ol, run: () => run('ol') },
  ],
]

const moreItems: { command: DocCommand | 'table'; label: MessageKey; icon: IconName }[] = [
  { command: 'quote', label: 'request.docs.quote', icon: 'TextQuote' },
  { command: 'pre', label: 'request.docs.pre', icon: 'SquareCode' },
  { command: 'table', label: 'request.docs.table', icon: 'Table' },
  { command: 'hr', label: 'request.docs.divider', icon: 'Minus' },
]
</script>

<template>
  <div class="doc-head">
    <div class="doc-tools">
      <div class="doc-blk">
        <IconButton
          variant="bare"
          size="bar"
          class="doc-tb doc-blk-btn"
          :class="{ on: openMenu === 'block' }"
          :hint="t('request.docs.styleTitle')"
          @mousedown.prevent="toggleMenu('block')"
        >
          <span class="cap-line">{{ blockLabel }}</span>
          <Icon name="ChevronDown" :size="9" :stroke-width="3" class="doc-blk-caret" />
        </IconButton>
        <div v-if="openMenu === 'block'" class="doc-pop doc-blk-pop">
          <button
            v-for="item in blockItems"
            :key="item.tag"
            type="button"
            class="doc-blk-item"
            :style="item.style"
            @mousedown.prevent="run(item.tag)"
          >
            <span class="cap-line">{{ item.label }}</span>
            <Icon
              v-if="blankBlock === item.tag"
              name="Check"
              :size="12"
              class="doc-check"
            />
          </button>
        </div>
      </div>

      <template v-for="(group, index) in toolGroups" :key="index">
        <span class="doc-sep"></span>
        <IconButton
          v-for="tool in group"
          :key="tool.key"
          variant="bare"
          size="bar"
          class="doc-tb"
          :class="{ on: tool.active?.() }"
          :hint="t(tool.hint)"
          @mousedown.prevent="tool.run()"
        >
          <span v-if="tool.letter" class="doc-letter cap-line" :class="`doc-${tool.key}`">{{ tool.letter }}</span>
          <Icon v-else-if="tool.icon" :name="tool.icon" :size="14" />
        </IconButton>
      </template>

      <div class="doc-more">
        <IconButton
          variant="bare"
          size="bar"
          class="doc-tb"
          :class="{ on: openMenu === 'more' }"
          :hint="t('request.docs.moreTitle')"
          @mousedown.prevent="toggleMenu('more')"
        >
          <Icon name="Ellipsis" :size="12" />
        </IconButton>
        <div v-if="openMenu === 'more'" class="doc-pop doc-more-pop">
          <button
            v-for="item in moreItems"
            :key="item.command"
            type="button"
            class="doc-more-item"
            @mousedown.prevent="run(item.command)"
          >
            <Icon :name="item.icon" :size="12" />
            <span class="cap-line">{{ t(item.label) }}</span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.doc-head {
  @apply flex flex-none items-center;
  box-sizing: border-box;
  min-height: 2.75rem;
  gap: 0.5rem;
  padding: 0.5rem 1rem 0.5rem 0.875rem;
  border-bottom: 1px solid var(--line2);
}

.doc-tools {
  @apply flex flex-none items-center min-w-0;
  gap: 0.0625rem;
}

.doc-tools :deep(.doc-tb.on) {
  @apply text-text;
  background: var(--bg-hover);
}

.doc-tools :deep(.doc-tb) {
  min-width: 1.75rem;
  height: 1.75rem;
  border-radius: 0.4375rem;
}

.doc-letter {
  font-size: var(--text-14);
  font-weight: 700;
}

.doc-italic {
  font-family: Georgia, serif;
  font-size: var(--text-14);
  font-weight: 500;
  font-style: italic;
}

.doc-sep {
  @apply flex-none;
  width: 1px;
  height: 1rem;
  background: var(--border);
  margin: 0 0.1875rem;
}

.doc-blk,
.doc-more {
  @apply relative flex-none;
}

.doc-tools :deep(.doc-blk-btn) {
  width: 6.5rem;
  justify-content: space-between;
  gap: 0.3125rem;
  padding: 0 0.3125rem 0 0.5rem;
  font-size: var(--text-13);
}

.doc-blk-caret {
  @apply flex-none text-text-tertiary;
}

.doc-pop {
  @apply absolute flex flex-col;
  z-index: 21;
  border-radius: 0.75rem;
  background: var(--pop);
  backdrop-filter: var(--blur-overlay);
  -webkit-backdrop-filter: var(--blur-overlay);
  box-shadow: var(--popshadow);
  padding: 0.3125rem;
  gap: 0.0625rem;
}

.doc-blk-pop {
  inset-inline-start: 0;
  top: 2rem;
  width: 12.5rem;
}

.doc-blk-item {
  @apply flex items-center justify-between cursor-pointer border-0 bg-transparent text-text;
  height: 2.125rem;
  padding: 0 0.625rem;
  border-radius: 0.5rem;
  font-family: inherit;
}

.doc-blk-item:hover,
.doc-more-item:hover {
  background: var(--bg-hover);
}

.doc-check {
  @apply text-accent;
}

.doc-more-pop {
  inset-inline-end: 0;
  top: 2rem;
  width: 12.5rem;
}

.doc-more-item {
  @apply flex items-center cursor-pointer border-0 bg-transparent text-text;
  height: 2rem;
  gap: 0.625rem;
  padding: 0 0.625rem;
  border-radius: 0.5rem;
  font-family: inherit;
  font-size: inherit;
}
</style>
