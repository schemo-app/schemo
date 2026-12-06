<script setup lang="ts">
import { computed } from 'vue'
import { System } from '../bindings/schemo/internal/app'
import { useCollectionsStore } from './stores/collections'
import { useRecordsStore } from './stores/records'
import { useAppEvents } from './composables/useAppEvents'
import { useGlobalShortcuts } from './composables/useGlobalShortcuts'
import { useNativeMenu } from './composables/useNativeMenu'
import { useSidebarToggle } from './composables/useSidebarToggle'
import { useStartup } from './composables/useStartup'
import { useTitleTips } from './composables/useTitleTips'
import { useCollectionKeys } from './composables/useTreeNavigation'
import { useUpdateCheck } from './composables/useUpdateCheck'
import AppContent from './components/layout/AppContent.vue'
import AppDialogs from './components/layout/AppDialogs.vue'
import AppHeader from './components/layout/AppHeader.vue'
import AppSidebar from './components/layout/AppSidebar.vue'
import AppSidebarRail from './components/layout/AppSidebarRail.vue'
import AppStatusBar from './components/layout/AppStatusBar.vue'
import StartupFailure from './components/layout/StartupFailure.vue'
import Toast from './components/ui/Toast.vue'

const { status, ready, retrying, title, folderRefused, retry } = useStartup()
const { hidden: sidebarHidden } = useSidebarToggle()
const { available: updateAvailable, latest: updateVersion } = useUpdateCheck()
const availableVersion = computed(() => (updateAvailable.value ? updateVersion.value : ''))

useTitleTips()
useAppEvents(useRecordsStore(), useCollectionsStore(), ready)
useGlobalShortcuts()
useCollectionKeys()
useNativeMenu()
</script>

<template>
  <div class="app">
    <StartupFailure v-if="status && !ready" :status :title :folder-refused :retrying @retry="retry" />

    <template v-else-if="ready">
      <div class="body">
        <AppSidebar v-if="!sidebarHidden" />
        <div class="main-col">
          <AppHeader />
          <div class="workspace-row">
            <AppSidebarRail v-if="sidebarHidden" />
            <AppContent />
          </div>
        </div>
      </div>
      <AppStatusBar :update-version="availableVersion" @open-update="System.ShowAbout()" />
    </template>
  </div>

  <AppDialogs v-if="ready" />
  <Toast />
</template>

<style scoped>
@reference "./style.css";

.workspace-row {
  @apply flex flex-1 min-w-0 min-h-0;
}

.main-col {
  @apply flex-1 min-w-0 min-h-0 flex flex-col;
}
</style>
