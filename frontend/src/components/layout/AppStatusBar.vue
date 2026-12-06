<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { DropdownMenuRoot, DropdownMenuTrigger } from 'reka-ui'
import { System } from '../../../bindings/schemo/internal/app'
import { ProxyMode } from '../../../bindings/schemo/internal/domain'
import DropdownMenuContent from '../ui/DropdownMenuContent.vue'
import DropdownMenuItem from '../ui/DropdownMenuItem.vue'
import DropdownMenuSeparator from '../ui/DropdownMenuSeparator.vue'
import { useSetting, useSettings } from '../../composables/useSettings'
import { useProxyHealth } from '../../composables/useProxyHealth'
import { proxyAddress, proxyBarText, proxyProbeText } from '../../lib/proxyStatus'
import { useTabsStore } from '../../stores/tabs'
import { useCaptureStore } from '../../stores/capture'
import { useWorkspacesStore, workspaceName } from '../../stores/workspaces'
import { useSyncStore } from '../../stores/sync'
import { SyncState } from '../../../bindings/schemo/internal/domain'
import { useSidebarToggle } from '../../composables/useSidebarToggle'
import { useCommands } from '../../composables/useCommands'
import { useMcp } from '../../composables/useMcp'
import { t } from '../../i18n'
import Icon from '../ui/Icon.vue'

// The bar along the foot: what is being captured, how the workspace is doing and what the MCP server is
// up to. Everything here is a reading of a store or of Go's status.
const props = defineProps<{ updateVersion?: string }>()
defineEmits<{ 'open-update': [] }>()

const tabs = useTabsStore()
const capture = useCaptureStore()
const workspaces = useWorkspacesStore()
const sync = useSyncStore()

const captureTabs = computed(() => capture.tabList.length)
const recText = computed(() => {
  if (!capture.connected) return t('status.captureIdle')
  if (capture.recording) {
    return t('status.captureRecording', { tabs: t('status.captureTabs', captureTabs.value) })
  }
  return t('status.capturePaused')
})

const activeName = computed(() =>
  workspaces.active ? workspaceName(workspaces.active) : t('workspaces.personal')
)
// A workspace that reached the server is synced; one that never left this machine says so, and a
// linked one that has not come down yet is still syncing. The name is in the tooltip.
const syncedWorkspace = computed(() => sync.workspaces.find((one) => one.id === workspaces.activeId))
const synced = computed(() => Boolean(syncedWorkspace.value?.remoteId))
const syncText = computed(() => {
  const workspace = syncedWorkspace.value
  if (!workspace?.remoteId) return t('status.syncLocal')
  if (!workspace.syncedAt && workspace.state !== SyncState.SyncPaused) return t('status.syncing')
  return t('status.syncSynced')
})
const syncTitle = computed(() => t('status.syncTitle', { name: activeName.value }))

const { hidden: sidebarHidden, toggle: toggleSidebar } = useSidebarToggle()
const { hint } = useCommands()
const sidebarHint = computed(() => {
  const keys = hint('sidebar')
  return keys ? `${t('status.sidebar')} · ${keys}` : t('status.sidebar')
})

// The composable holds the state and follows the server's own event, so a switch thrown in the
// settings window reaches this bar; the mount reads a server that is already listening.
const { running: mcpRunning, agents: mcpAgents, loadMCP } = useMcp()

onMounted(() => void loadMCP())

const mcpText = computed(() => {
  if (!mcpRunning.value) return t('status.mcpOff')
  return t('status.mcpAgents', { agents: t('status.mcpAgentCount', mcpAgents.value.length) })
})

function openMcp() {
  System.ShowSettings('mcp')
}

const proxy = useSetting('proxy')
const { saveOrToast } = useSettings()

const proxyAddressText = computed(() => proxyAddress(proxy.value))
const { probe: proxyProbe, health: proxyHealth, check: checkProxy } = useProxyHealth()
const proxyDot = computed(() => ({ ok: 'dot-ok', fail: 'dot-bad', idle: 'dot-local' })[proxyHealth.value])
// The tooltip says how the last test went, in the settings pane's words; reached is working.
const proxyHint = computed(() => {
  const held = proxyProbe.value
  if (!held || proxyHealth.value === 'idle') return t('settings.cat.proxy')
  if (proxyHealth.value === 'ok') return t('settings.proxy.probeOk', { ms: String(held.millis) })
  return proxyProbeText(held, '')
})
const proxyModes = computed(() => [
  { mode: ProxyMode.ProxyOff, label: t('settings.proxy.modeOff'), meta: '' },
  { mode: ProxyMode.ProxySystem, label: t('settings.proxy.modeSystem'), meta: '' },
  { mode: ProxyMode.ProxyManual, label: t('settings.proxy.modeManual'), meta: proxyAddressText.value },
])

// A custom proxy with no address would send everything direct: the settings are where one is typed.
function chooseProxy(mode: ProxyMode) {
  if (mode === ProxyMode.ProxyManual && !proxyAddressText.value) {
    openProxySettings()
    return
  }
  if (mode !== proxy.value.mode) void saveOrToast({ proxy: { mode } })
}

function openProxySettings() {
  System.ShowSettings('proxy')
}
</script>

<template>
  <footer class="status-bar">
    <button type="button" class="status-btn" :title="t('sidebar.capture')" @click="tabs.openCapture()">
      <span class="status-dot" :class="capture.recording ? 'dot-rec' : 'dot-idle'"></span>
      <span class="cap-line">{{ recText }}</span>
    </button>
    <button
      type="button"
      class="status-btn status-icon-btn"
      :title="capture.recording ? t('status.pauseCapture') : t('status.resumeCapture')"
      @click="capture.toggle()"
    >
      <Icon v-if="capture.recording" name="Pause" :size="12" />
      <Icon v-else name="Play" :size="12" />
    </button>

    <span class="status-sep"></span>

    <button type="button" class="status-btn" :title="syncTitle" @click="workspaces.openSheet()">
      <span class="status-dot" :class="synced ? 'dot-ok' : 'dot-local'"></span>
      <span class="cap-line">{{ syncText }}</span>
    </button>

    <span class="status-sep"></span>

    <button type="button" class="status-btn" @click="openMcp()">
      <span class="status-dot" :class="mcpRunning ? 'dot-ok' : 'dot-local'"></span>
      <span class="cap-line">{{ mcpText }}</span>
    </button>

    <span class="status-sep"></span>

    <DropdownMenuRoot @update:open="(open: boolean) => open && checkProxy()">
      <DropdownMenuTrigger as-child>
        <button type="button" class="status-btn" :title="proxyHint">
          <span class="status-dot" :class="proxyDot"></span>
          <span class="cap-line">{{ proxyBarText(proxy) }}</span>
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent class="proxy-menu" side="top" align="start">
        <DropdownMenuItem
          v-for="one in proxyModes"
          :key="one.mode"
          class="proxy-option"
          :class="{ on: one.mode === proxy.mode }"
          @select="chooseProxy(one.mode)"
        >
          <span class="proxy-label">{{ one.label }}</span>
          <span v-if="one.meta" class="proxy-meta">{{ one.meta }}</span>
          <span class="proxy-check">
            <Icon v-if="one.mode === proxy.mode" name="Check" :size="12" />
          </span>
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem class="proxy-option" @select="openProxySettings()">
          {{ t('status.proxySettings') }}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenuRoot>

    <span class="status-spacer"></span>

    <button v-if="props.updateVersion" type="button" class="status-update" @click="$emit('open-update')">
      {{ t('status.updateAvailable', { version: props.updateVersion }) }}
    </button>

    <button
      type="button"
      class="status-btn status-icon-btn"
      :class="{ on: !sidebarHidden }"
      :title="sidebarHint"
      @click="toggleSidebar()"
    >
      <Icon name="PanelLeft" :size="14" />
    </button>
  </footer>
</template>

<style scoped>
@reference "../../style.css";

.status-bar {
  @apply flex items-center flex-none;
  height: 1.75rem;
  gap: 0.25rem;
  padding: 0 0.5rem 0 0.75rem;
  background: var(--chrome);
  border-top: 1px solid var(--line2);
  font-size: var(--text-12);
  color: var(--text-secondary);
  white-space: nowrap;
  overflow: hidden;
  z-index: 40;
}

.status-btn {
  @apply flex items-center gap-1.5 flex-none;
  height: 1.5rem;
  padding: 0 0.3125rem;
  border: 0;
  border-radius: 0.375rem;
  background: transparent;
  color: inherit;
  font: inherit;
  cursor: default;
}

.status-btn:hover,
.status-btn[data-state='open'] {
  background: var(--bg-hover);
  color: var(--text);
}

.status-icon-btn {
  @apply flex items-center justify-center flex-none;
  width: 1.5rem;
  height: 1.5rem;
  border: 0;
  border-radius: 0.375rem;
  background: transparent;
  color: var(--text-tertiary);
  cursor: default;
}

.status-icon-btn:hover {
  background: var(--bg-hover);
  color: var(--text);
}

.status-icon-btn.on {
  color: var(--accent);
}

.status-dot {
  @apply flex-none;
  width: 0.4375rem;
  height: 0.4375rem;
  border-radius: 999px;
}

.dot-rec {
  background: var(--red);
  box-shadow: 0 0 0 0.25rem rgb(200 64 42 / 18%);
}

.dot-idle {
  background: var(--text-tertiary);
}

.dot-ok {
  background: var(--green);
}

.dot-local {
  background: var(--text-tertiary);
}

.dot-bad {
  background: var(--red);
}

.proxy-menu {
  display: flex;
  flex-direction: column;
  gap: 1px;
  width: 248px;
  min-width: 0;
}

.proxy-option {
  gap: 9px;
  height: 28px;
  padding: 0 8px;
  border-radius: 7px;
  font-size: var(--text-13);
}

.proxy-option.on {
  background: var(--bg-hover);
}

.proxy-label {
  flex: 1;
  min-width: 0;
  white-space: nowrap;
}

.proxy-option.on .proxy-label {
  font-weight: 600;
}

.proxy-meta {
  flex: none;
  font-size: var(--text-12);
  color: var(--text-tertiary);
  white-space: nowrap;
}

.proxy-check {
  display: flex;
  flex: none;
  width: 12px;
  height: 12px;
  color: var(--text-secondary);
}

.status-sep {
  @apply flex-none;
  width: 1px;
  height: 0.75rem;
  background: var(--border);
  margin: 0 0.3125rem;
}

.status-spacer {
  @apply flex-1;
}

.status-update {
  @apply flex-none;
  height: 1.5rem;
  padding: 0 0.5rem;
  border: 0;
  border-radius: 0.375rem;
  background: transparent;
  color: var(--accent);
  font: inherit;
  cursor: default;
}

.status-update:hover {
  background: var(--accent-soft);
}
</style>
