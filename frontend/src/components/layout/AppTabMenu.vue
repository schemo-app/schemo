<script setup lang="ts">
import { TabKind, type Tab } from '../../../bindings/schemo/internal/domain'
import { t } from '../../i18n'
import { useCommands } from '../../composables/useCommands'
import { useTabsStore } from '../../stores/tabs'
import ContextMenuContent from '../ui/ContextMenuContent.vue'
import ContextMenuItem from '../ui/ContextMenuItem.vue'
import ContextMenuSeparator from '../ui/ContextMenuSeparator.vue'

// A tab's context menu: keeping, pinning and duplicating it, the steps that belong to what it
// shows, and the closes. It opens under the tab it was asked on, `anchor`.
defineProps<{
  tab: Tab
  anchor: HTMLElement | undefined
  // Whether the tab shows a collection node, which renaming the tab renames.
  renamable: boolean
  // Whether it edits a request with an address, which can be saved to a collection.
  saveable: boolean
}>()

const emit = defineEmits<{
  rename: []
  save: []
  reveal: []
}>()

const tabs = useTabsStore()
const { hint } = useCommands()
</script>

<template>
  <ContextMenuContent class="tab-menu" :reference="anchor" side="bottom" align="start" :side-offset="6">
    <ContextMenuItem v-if="tab.preview" icon="Bookmark" @select="tabs.keep(tab.id)">
      {{ t('tabs.keep') }}
    </ContextMenuItem>
    <ContextMenuItem icon="Pin" @select="tabs.pin(tab.id, !tab.pinned)">
      {{ tab.pinned ? t('tabs.unpin') : t('tabs.pin') }}
    </ContextMenuItem>
    <ContextMenuItem v-if="tab.kind === TabKind.TabKindRequest" icon="Copy" @select="tabs.duplicate(tab.id)">
      {{ t('tabs.duplicate') }}
    </ContextMenuItem>
    <ContextMenuItem v-if="renamable" icon="Pencil" @select="emit('rename')">
      {{ t('tabs.rename') }}
    </ContextMenuItem>
    <ContextMenuItem
      v-if="saveable"
      icon="Download"
      :shortcut="hint('save')"
      @select="emit('save')"
    >
      {{ t('tabs.saveToCollection') }}
    </ContextMenuItem>
    <ContextMenuItem
      v-if="tab.record || tab.ref"
      :icon="tab.record ? 'Clock' : 'PanelLeft'"
      @select="emit('reveal')"
    >
      {{ tab.record ? t('tabs.showInHistory') : t('tabs.revealInSide') }}
    </ContextMenuItem>
    <ContextMenuSeparator />
    <ContextMenuItem icon="X" :shortcut="hint('closeTab')" @select="tabs.close(tab.id)">
      {{ t('tabs.closeTab') }}
    </ContextMenuItem>
    <ContextMenuItem icon="X" :shortcut="hint('closeOthers')" @select="tabs.closeOthers(tab.id)">
      {{ t('tabs.closeOthers') }}
    </ContextMenuItem>
    <ContextMenuItem icon="X" @select="tabs.closeRight(tab.id)">
      {{ t('tabs.closeRight') }}
    </ContextMenuItem>
    <ContextMenuItem
      icon="Undo2"
      :shortcut="hint('reopenTab')"
      :disabled="!tabs.canReopen"
      @select="tabs.reopenClosed()"
    >
      {{ t('tabs.reopen') }}
    </ContextMenuItem>
  </ContextMenuContent>
</template>
