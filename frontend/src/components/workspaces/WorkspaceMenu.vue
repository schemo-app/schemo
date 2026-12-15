<script setup lang="ts">
import { DropdownMenuRadioGroup } from 'reka-ui'
import DropdownMenuChoice from '../ui/DropdownMenuChoice.vue'
import DropdownMenuContent from '../ui/DropdownMenuContent.vue'
import DropdownMenuItem from '../ui/DropdownMenuItem.vue'
import DropdownMenuSeparator from '../ui/DropdownMenuSeparator.vue'
import Icon from '../ui/Icon.vue'
import WorkspaceAvatar from './WorkspaceAvatar.vue'
import { useWorkspacesStore, workspaceName } from '../../stores/workspaces'
import { useWorkspaceCounts } from '../../composables/useWorkspaceCounts'
import { t } from '../../i18n'
import { switchWorkspace } from '../../lib/switchWorkspace'

defineProps<{ side?: 'right' | 'bottom' }>()

const workspaces = useWorkspacesStore()
const { metaOf } = useWorkspaceCounts()

async function choose(id: string) {
  await switchWorkspace(id)
}
</script>

<template>
  <DropdownMenuContent class="ws-menu" :class="{ 'ws-menu-wide': side !== 'right' }" align="start" :side="side">
    <DropdownMenuRadioGroup :model-value="workspaces.activeId">
      <DropdownMenuChoice
        v-for="workspace in workspaces.list"
        :key="workspace.id"
        :value="workspace.id"
        :title="metaOf(workspace)"
        @select="choose(workspace.id)"
      >
        <template #lead><span class="ws-mark"><WorkspaceAvatar :workspace size="sm" /></span></template>
        {{ workspaceName(workspace) }}
      </DropdownMenuChoice>
    </DropdownMenuRadioGroup>

    <!-- The two ways out are menu items and not plain buttons: a panel that stayed open behind the
    window it just opened would be a second thing on screen, and closing on the way out is what an
    item does. -->
    <DropdownMenuSeparator />
    <DropdownMenuItem @select="workspaces.openCreate()">
      <span class="ws-mark"><Icon name="Plus" :size="14" /></span>
      <span class="menu-label-text cap-line">{{ t('workspaces.createMenu') }}</span>
    </DropdownMenuItem>
    <DropdownMenuItem @select="workspaces.openSheet()">
      <span class="ws-mark"><Icon name="SlidersHorizontal" :size="14" /></span>
      <span class="menu-label-text cap-line">{{ t('workspaces.configure') }}</span>
    </DropdownMenuItem>
  </DropdownMenuContent>
</template>

<style scoped>
@reference "../../style.css";

.ws-mark {
  @apply flex items-center justify-center flex-none;
  width: 1.25rem;
  color: var(--text-secondary);
}

</style>
