<script setup lang="ts">
import { computed, ref } from 'vue'
import { ContextMenuSub, ContextMenuSubContent, ContextMenuSubTrigger } from 'reka-ui'
import ContextMenuContent from '../ui/ContextMenuContent.vue'
import ContextMenuItem from '../ui/ContextMenuItem.vue'
import ContextMenuSeparator from '../ui/ContextMenuSeparator.vue'
import Icon from '../ui/Icon.vue'
import { usePlatform } from '../../composables/usePlatform'
import { useCommands } from '../../composables/useCommands'
import { methodInkClass } from '../../lib/format'
import { removeChord, renameChord } from '../../lib/treeKeys'
import { sendRequest } from '../../lib/intents'
import { callOrToast } from '../../lib/calls'
import { t } from '../../i18n'
import { useToast } from '../../composables/useToast'
import { useCopyFeedback } from '../../composables/useCopyFeedback'
import { useCollectionsStore, type CollectionSection } from '../../stores/collections'
import { draftById } from '../../stores/content'
import { usePublicationsStore } from '../../stores/publications'
import { useTransferStore } from '../../stores/transfer'
import { useWorkspacesStore } from '../../stores/workspaces'
import { Format } from '../../../bindings/schemo/internal/convert/command'
import type { DraftID } from '../../../bindings/schemo/internal/domain'
import { Drafts } from '../../../bindings/schemo/internal/request'
import type { TreeRow } from '../../lib/treeRows'

const { row, targets } = defineProps<{
  row: TreeRow
  targets: { id: string; name: string }[]
}>()

// Only the edits that belong to the tree's own editor go back to it.
const emit = defineEmits<{
  newRequest: []
  newFolder: []
  runAll: []
  rename: []
  export: []
  remove: []
  moveTo: [string]
}>()

const collections = useCollectionsStore()
const publications = usePublicationsStore()
const transfer = useTransferStore()
const workspaces = useWorkspacesStore()
const toast = useToast()
const { copy } = useCopyFeedback()
const { isMac, keyLabel } = usePlatform()
const { hint, offered } = useCommands()

const writable = computed(() => workspaces.canWrite)

// A folder inside a published one shares the page of the folder that holds it.
const shared = computed(() => publications.markOf(row.id)?.page != null)

const removeKey = computed(() => removeChord(isMac.value))

const isCollection = computed(() => row.kind === 'collection')
const otherCollections = computed(() => targets.filter((target) => target.id !== row.id))

function open() {
  void collections.select(row.id)
}

// Sending, sections and sharing belong to the row's own page, so the row is shown first.
async function send() {
  await collections.select(row.id)
  void sendRequest.trigger()
}

async function openSection(section: CollectionSection) {
  await collections.select(row.id)
  collections.pendingSection = section
}

// Open requests copy their current edits; a closed request is read without changing the tab strip.
async function copyAs(format: Format) {
  const workspace = workspaces.activeId
  const draft = draftById(row.id as DraftID) ??
    (await callOrToast(Drafts.OpenNode(row.id), 'collections.readFailed'))?.draft
  if (!draft || workspaces.activeId !== workspace) return
  const answer = await callOrToast(Drafts.CopyAs(draft, format), 'response.copyFailed')
  if (!answer || workspaces.activeId !== workspace) return
  if (await copy(answer.text)) toast.show(t('common.copied'))
}

// The closing menu keeps focus until its animation ends; opening the popover sooner dismisses it.
const sharing = ref(false)

async function afterClose() {
  if (!sharing.value) return
  sharing.value = false
  await collections.select(row.id)
  publications.openShare(row.id)
}

const removeLabel = computed(() =>
  isCollection.value ? t('collections.deleteCollection') : t('common.delete')
)

const head = computed(() =>
  isCollection.value ? t('collections.headCollection', { name: row.name, n: row.count }) : row.name
)
</script>

<template>
  <ContextMenuContent class="tree-menu" @close-auto-focus="afterClose">
    <div class="menu-head">
      <span v-if="row.kind === 'request'" class="menu-head-method" :class="methodInkClass(row.method)">
        {{ row.method }}
      </span>
      <span class="menu-head-title">{{ head }}</span>
    </div>

    <template v-if="isCollection">
      <ContextMenuItem icon="Plus" :shortcut="hint('newRequest')" :disabled="!writable" @select="emit('newRequest')">
        {{ t('collections.newRequest') }}
      </ContextMenuItem>
      <ContextMenuItem icon="Folder" :disabled="!writable" @select="emit('newFolder')">
        {{ t('collections.newFolder') }}
      </ContextMenuItem>
      <ContextMenuItem icon="ExternalLink" @select="open()">
        {{ t('collections.openCollection') }}
      </ContextMenuItem>
      <ContextMenuItem icon="Play" :shortcut="offered('run') ? hint('run') : ''" :disabled="row.count === 0" @select="emit('runAll')">
        {{ t('collections.runAll') }}
      </ContextMenuItem>
      <ContextMenuSeparator />
      <ContextMenuItem icon="Lock" @select="openSection('auth')">
        {{ t('collections.subAuth') }}
      </ContextMenuItem>
      <ContextMenuItem icon="Braces" @select="openSection('vars')">
        {{ t('collections.subVars') }}
      </ContextMenuItem>
      <ContextMenuSeparator />
    </template>

    <template v-else>
      <ContextMenuItem icon="ExternalLink" :shortcut="keyLabel('enter')" @select="open()">
        {{ t('collections.openRequest') }}
      </ContextMenuItem>
      <ContextMenuItem icon="Send" :shortcut="hint('send')" @select="send()">
        {{ t('collections.sendRequest') }}
      </ContextMenuItem>
      <ContextMenuSeparator />
    </template>

    <ContextMenuItem icon="Pencil" :shortcut="renameChord" :disabled="!writable" @select="emit('rename')">
      {{ t('collections.rename') }}
    </ContextMenuItem>
    <ContextMenuItem icon="Copy" :shortcut="hint('duplicate')" :disabled="!writable" @select="collections.duplicate(row.id)">
      {{ t('collections.duplicate') }}
    </ContextMenuItem>

    <ContextMenuSub v-if="!isCollection">
      <ContextMenuSubTrigger class="menu-item" :disabled="!writable">
        <span class="menu-mark"><Icon name="FolderInput" :size="14" :stroke-width="1.8" /></span>
        <span class="menu-label-text cap-line">{{ t('collections.moveTo') }}</span>
        <Icon name="ChevronRight" :size="8" :stroke-width="2.8" class="menu-caret" />
      </ContextMenuSubTrigger>
      <ContextMenuSubContent class="menu tree-submenu" :collision-padding="8">
        <div class="menu-options">
          <ContextMenuItem
            v-for="target in otherCollections"
            :key="target.id"
            icon="Folder"
            @select="emit('moveTo', target.id)"
          >
            {{ target.name }}
          </ContextMenuItem>
          <ContextMenuItem v-if="otherCollections.length === 0" disabled>
            <span class="menu-mark"></span>
            <span class="menu-label-text cap-line">{{ t('collections.noOtherCollections') }}</span>
          </ContextMenuItem>
        </div>
      </ContextMenuSubContent>
    </ContextMenuSub>

    <template v-if="!isCollection">
      <ContextMenuSeparator />
      <ContextMenuItem icon="CodeXml" @select="copyAs(Format.FormatCurl)">
        {{ t('collections.copyCurl') }}
      </ContextMenuItem>
      <ContextMenuItem icon="Link" @select="copyAs(Format.FormatURL)">
        {{ t('collections.copyAddress') }}
      </ContextMenuItem>
    </template>

    <template v-else>
      <ContextMenuItem icon="Upload" @select="emit('export')">
        {{ t('collections.export') }}
      </ContextMenuItem>
      <ContextMenuItem icon="Radio" @select="sharing = true">
        {{ t(shared ? 'publications.publicationMenu' : 'publications.shareMenu') }}
      </ContextMenuItem>
      <ContextMenuItem icon="Download" :disabled="!writable" @select="transfer.askImport(row.id)">
        {{ t('collections.importInto') }}
      </ContextMenuItem>
      <ContextMenuItem icon="RefreshCw" :disabled="!writable" @select="transfer.askSpec(row.id)">
        {{ t('collections.updateFromSpec') }}
      </ContextMenuItem>
    </template>

    <ContextMenuSeparator />
    <ContextMenuItem
      icon="Trash2"
      :shortcut="removeKey"
      class="danger"
      :disabled="!writable"
      @select="emit('remove')"
    >
      {{ removeLabel }}
    </ContextMenuItem>
  </ContextMenuContent>
</template>
