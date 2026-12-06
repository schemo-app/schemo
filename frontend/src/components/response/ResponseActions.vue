<script setup lang="ts">
import { DropdownMenuRoot as DropdownMenu, DropdownMenuTrigger } from 'reka-ui'
import { History } from '../../../bindings/schemo/internal/request'
import { t } from '../../i18n'
import { callOrToast } from '../../lib/calls'
import type { RecordView } from '../../lib/requestRecord'
import type { ResponseTab } from '../../lib/responseView'
import { useResponseCookies } from '../../composables/useResponseCookies'
import { useToast } from '../../composables/useToast'
import DropdownMenuContent from '../ui/DropdownMenuContent.vue'
import DropdownMenuItem from '../ui/DropdownMenuItem.vue'
import Icon from '../ui/Icon.vue'
import IconButton from '../ui/IconButton.vue'

// The marks at the end of the response row, by reading: the cookies' undo and manager, the copy
// (a menu once a node or an export has something of its own to copy), saving a binary body, and
// formatting the raw text.
const { record, tab } = defineProps<{
  record: RecordView
  tab: ResponseTab
  copyText: string | null
  copied: boolean
  copyIsMenu: boolean
  // The selected node's path, when one is selected in the tree, the map or the table.
  nodePath: string | null
  exportFormats: readonly { id: string; label: string }[]
  canFormat: boolean
  formatted: boolean
  formatting: boolean
}>()

const emit = defineEmits<{
  copy: [text: string]
  copySelected: []
  copyExport: [format: string]
  format: []
}>()

const toast = useToast()
const cookies = useResponseCookies(() => record)
const { touched: wroteCookies, undoing } = cookies

async function saveBody() {
  const written = await callOrToast(
    History.SaveResponseBody(t('response.binary.saveTitle'), record.id),
    'response.binary.saveFailed'
  )
  if (written) toast.show(t('browser.saved'))
}
</script>

<template>
  <template v-if="tab === 'cookies'">
    <IconButton
      v-if="wroteCookies"
      variant="bare"
      size="bar"
      class="row-mark"
      :disabled="undoing"
      :hint="t('cookies.undo')"
      @click="cookies.undo"
    >
      <Icon name="Undo2" :size="14" />
    </IconButton>
    <IconButton
      variant="bare"
      size="bar"
      class="row-mark"
      :hint="t('response.cookies.manager')"
      @click="cookies.openManager"
    >
      <Icon name="Cookie" :size="14" />
    </IconButton>
  </template>
  <DropdownMenu v-else-if="copyIsMenu">
    <DropdownMenuTrigger as-child>
      <!-- The mark carries the meaning and the caret says there is more behind it: a menu
           is the one control of the row that keeps a second mark, and it keeps no word. -->
      <button
        type="button"
        class="row-action"
        :title="t('common.copy')"
        :aria-label="t('common.copy')"
      >
        <Icon :name="copied ? 'Check' : 'Copy'" :size="14" />
        <Icon name="ChevronDown" :size="9" :stroke-width="3" class="row-action-caret" />
      </button>
    </DropdownMenuTrigger>
    <DropdownMenuContent class="copy-menu" :side-offset="4">
      <DropdownMenuItem @select="emit('copy', copyText ?? '')">{{ t('response.copyBody') }}</DropdownMenuItem>
      <template v-if="nodePath !== null">
        <DropdownMenuItem @select="emit('copySelected')">{{ t('response.copySelected') }}</DropdownMenuItem>
        <DropdownMenuItem @select="emit('copy', nodePath)">{{ t('inspector.copyPath') }}</DropdownMenuItem>
      </template>
      <DropdownMenuItem v-for="f in exportFormats" :key="f.id" @select="emit('copyExport', f.id)">
        {{ f.label }}
      </DropdownMenuItem>
    </DropdownMenuContent>
  </DropdownMenu>
  <IconButton
    v-else-if="copyText !== null"
    variant="bare"
    size="bar"
    class="row-mark"
    :hint="copied ? t('common.copied') : t('common.copy')"
    @click="emit('copy', copyText)"
  >
    <Icon :name="copied ? 'Check' : 'Copy'" :size="14" />
  </IconButton>
  <IconButton
    v-else-if="tab === 'body' && record.responseBinary"
    variant="bare"
    size="bar"
    class="row-mark"
    :hint="t('response.binary.saveTitle')"
    :aria-label="t('response.binary.saveTitle')"
    @click="saveBody"
  >
    <Icon name="Download" :size="14" />
  </IconButton>
  <IconButton
    v-if="canFormat"
    variant="bare"
    size="bar"
    class="row-mark"
    :class="{ on: formatted }"
    :hint="t('response.raw.format')"
    :aria-label="t('response.raw.format')"
    :aria-pressed="formatted"
    :disabled="formatting"
    @click="emit('format')"
  >
    <Icon name="AlignLeft" :size="14" />
  </IconButton>
</template>

<style scoped>
@reference "../../style.css";

/* The one control of the row that is a menu, and the one that keeps a second mark. A plain button
   and not IconButton: it is the menu's own trigger, and a tooltip's root cannot be one. */
.row-action {
  @apply inline-flex flex-none items-center justify-center gap-1 cursor-pointer border-0 text-text-secondary;
  height: 1.75rem;
  padding: 0 0.3125rem 0 0.4375rem;
  border-radius: 0.4375rem;
  background: transparent;
  --wails-draggable: no-drag;
}

.row-action:hover,
.row-action[data-state='open'] {
  @apply bg-bg-hover text-text;
}

.row-action-caret {
  @apply text-text-tertiary;
}
</style>
