<script setup lang="ts">
import { computed, defineAsyncComponent, onMounted, ref } from 'vue'
import WindowBar from '../components/layout/WindowBar.vue'
import { useSettings } from '../composables/useSettings'
import { useWailsEvent } from '../composables/useWailsEvent'
import { useAccount } from '../composables/useAccount'
import SignOutSheet from '../components/cloud/SignOutSheet.vue'
import { useSheetNotice } from '../composables/useSheetNotice'
import { t } from '../i18n'
import SettingsRail from '../components/settings/SettingsRail.vue'
import SettingsHeader from '../components/settings/SettingsHeader.vue'
import SettingsResults from '../components/settings/SettingsResults.vue'
// Panes load on demand; one window rarely needs them all.
const AccountPane = defineAsyncComponent(() => import('../components/settings/AccountPane.vue'))
const GeneralPane = defineAsyncComponent(() => import('../components/settings/GeneralPane.vue'))
const AppearancePane = defineAsyncComponent(() => import('../components/settings/AppearancePane.vue'))
const RequestsPane = defineAsyncComponent(() => import('../components/settings/RequestsPane.vue'))
const ProxyPane = defineAsyncComponent(() => import('../components/settings/ProxyPane.vue'))
const ExtensionPane = defineAsyncComponent(() => import('../components/settings/ExtensionPane.vue'))
const McpPane = defineAsyncComponent(() => import('../components/settings/McpPane.vue'))
const ShortcutsPane = defineAsyncComponent(() => import('../components/settings/ShortcutsPane.vue'))
const UpdatesPane = defineAsyncComponent(() => import('../components/settings/UpdatesPane.vue'))
import { asCategory, type CategoryId } from '../lib/settingsCategories'
import { settingsHits } from '../lib/settingsIndex'

const { loadSettings } = useSettings()
const { notice, clearNotice } = useSheetNotice()
// The sign-in is the account pane's own in this window, which draws the code there, so the only
// dialog left here is the way out.
const { signOutOpen, closeSignOut, signOut } = useAccount()

const active = ref<CategoryId>(asCategory(new URLSearchParams(location.search).get('tab')))
const query = ref('')

// The search is the window's own reading of what it draws: the index is a list of rows and their
// search words, and where a word stands in a title is a fact about the two texts, nothing more.
const hits = computed(() => settingsHits(query.value))
const counts = computed(() => {
  const out: Partial<Record<CategoryId, number>> = {}
  for (const hit of hits.value) out[hit.tab] = (out[hit.tab] ?? 0) + 1
  return out
})

function select(id: CategoryId) {
  active.value = id
  query.value = ''
  clearNotice()
}

// Enter in the search field opens the first row the query found, wherever it lives.
function openFirst() {
  const first = hits.value[0]
  if (first) select(first.tab)
}

onMounted(() => {
  void loadSettings()
})

// Another window can ask for a category.
useWailsEvent('settings-tab', (event) => {
  if (event.data) select(asCategory(event.data))
})
</script>

<template>
  <div class="settings-window">
    <WindowBar :title="t('settings.title')" framed strong />

    <div class="settings-body">
      <SettingsRail
        :active
        :query
        :counts
        @select="select"
        @search="query = $event"
        @open-first="openFirst"
      />

      <main class="settings-pane">
        <div class="pane-scroll">
          <SettingsHeader :active :query :count="hits.length" />

          <SettingsResults v-if="query.trim()" :hits @pick="select($event)" />

          <template v-else>
            <AccountPane v-if="active === 'account'" />
            <GeneralPane v-else-if="active === 'general'" />
            <AppearancePane v-else-if="active === 'appearance'" />
            <ShortcutsPane v-else-if="active === 'shortcuts'" />
            <RequestsPane v-else-if="active === 'requests'" />
            <ProxyPane v-else-if="active === 'proxy'" />
            <ExtensionPane v-else-if="active === 'extension'" />
            <McpPane v-else-if="active === 'mcp'" />
            <UpdatesPane v-else-if="active === 'updates'" />
          </template>
        </div>

        <div v-if="notice" class="pane-notice">{{ notice }}</div>
      </main>
    </div>

    <SignOutSheet v-if="signOutOpen" @close="closeSignOut()" @confirm="signOut($event)" />
  </div>
</template>

<style scoped>
@reference "../style.css";

.settings-window {
  @apply h-full flex flex-col bg-bg text-text select-none;
  line-height: normal;
}





.settings-body {
  @apply relative flex-1 flex min-h-0;
}

.settings-pane {
  @apply flex-1 min-w-0 flex flex-col;
}

.pane-scroll {
  @apply flex-1 min-h-0 overflow-y-auto flex flex-col;
  padding: 1.625rem 2rem 2.5rem;
  gap: 1.625rem;
}

.pane-notice {
  @apply flex-none text-13;
  padding: 0.625rem 1.25rem;
  border-top: 1px solid var(--border);
  color: var(--red-text);
}
</style>
