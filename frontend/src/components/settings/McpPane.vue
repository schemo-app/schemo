<script setup lang="ts">
import { computed, onMounted } from 'vue'
import SettingsRow from './SettingsRow.vue'
import SettingsSection from './SettingsSection.vue'
import SettingsStatus from './SettingsStatus.vue'
import SettingsSwitch from './SettingsSwitch.vue'
import Segment from '../ui/Segment.vue'
import Button from '../ui/Button.vue'
import Switch from '../ui/Switch.vue'
import CheckMark from '../ui/CheckMark.vue'
import type { Agent } from '../../../bindings/schemo/internal/agent'
import type { MCPMode } from '../../../bindings/schemo/internal/domain'
import { useFailure } from '../../composables/useFailure'
import { useSettings, type SettingsPatch } from '../../composables/useSettings'
import { useMcp } from '../../composables/useMcp'
import { useWorkspacesStore, workspaceName } from '../../stores/workspaces'
import { useCopyFeedback } from '../../composables/useCopyFeedback'
import { formatAgo, t } from '../../i18n'
import { metaLine } from '../../lib/format'
import { tintOf } from '../../lib/workspacePalette'
import { prettyJson } from '../../lib/json'

const settingsApi = useSettings()
const { settings } = settingsApi
const { running, failed, agents, command, scanAgents } = useMcp()
const workspaces = useWorkspacesStore()

const { failure, attempt } = useFailure()
const { copied, copy } = useCopyFeedback()

const mcp = computed(() => settings.value?.mcp ?? null)
const all = computed(() => workspaces.list ?? [])
const picked = computed(() => mcp.value?.workspaces ?? [])
const canSend = computed(() => mcp.value?.mode === 'send')

onMounted(() => {
  void scanAgents()
  if (!all.value.length) void workspaces.load()
})

const title = computed(() => {
  if (failed.value) return t('mcp.failedTitle')
  if (mcp.value?.enabled) return t('mcp.running')
  return t('mcp.off')
})

const note = computed(() => {
  if (failed.value) return t('mcp.failedNote')
  if (!mcp.value?.enabled) {
    // Turning the server on edits these agents' configs, so they are named before it does.
    const found = agents.value.map((agent) => agent.name).join(', ')
    return found ? t('mcp.offFound', { agents: found }) : t('mcp.offNote')
  }
  return canSend.value ? t('mcp.onNote') : t('mcp.onNoteRead')
})

const workspacesNote = computed(() => {
  if (mcp.value?.allWorkspaces) return t('mcp.workspacesAllNote')
  return t('mcp.workspacesPickNote', { n: picked.value.length, m: all.value.length })
})

function agentNote(agent: Agent): string {
  if (agent.failure) return t('mcp.agentFailed', { error: agent.failure })
  if (!agent.connected) return t('mcp.agentOff')
  if (!agent.lastAt) return t('mcp.agentReady')
  return metaLine(
    t('mcp.lastCall', { ago: formatAgo(agent.lastAt) }),
    t('mcp.callsToday', { n: agent.today })
  )
}

function toggleAgent(id: string, connected: boolean): void {
  const skipped = (mcp.value?.skipped ?? []).filter((held) => held !== id)
  void save({ skipped: connected ? skipped : [...skipped, id] })
}

function copyConfig(): void {
  const [binary, ...args] = command.value
  void copy(prettyJson({ mcpServers: { schemo: { command: binary, args } } }))
}

// One edit, one save and one apply: a refusal lands under the rows it was about, worded by the
// catalogue. The answering settings are the source of the rows, so what is drawn is what was saved.
async function save(patch: SettingsPatch['mcp']): Promise<void> {
  await attempt(() => settingsApi.save({ mcp: patch }))
}

function setMode(value: string): void {
  void save({ mode: value as MCPMode })
}

function pickWorkspaces(value: string): void {
  void save({ allWorkspaces: value === 'all' })
}

function toggleWorkspace(id: string): void {
  const next = picked.value.includes(id)
    ? picked.value.filter((held) => held !== id)
    : [...picked.value, id]
  void save({ workspaces: next })
}
</script>

<template>
  <div v-if="mcp" class="pane">
    <!-- Where the server stands: a lamp, what it is, and the one switch that decides it. -->
    <SettingsStatus :title :note :lamp="failed ? 'warn' : running ? 'live' : 'off'">
      <Switch
        :model-value="mcp.enabled"
        :aria-label="t('mcp.toggleTitle')"
        @update:model-value="save({ enabled: !!$event })"
      />
    </SettingsStatus>

    <template v-if="mcp.enabled">
      <SettingsSection :label="t('mcp.agents')">
        <template v-for="agent in agents" :key="agent.id">
          <SettingsSwitch
            v-if="agent.installed"
            :title="agent.name"
            :note="agentNote(agent)"
            :alarm="!!agent.failure"
            :model-value="!mcp.skipped?.includes(agent.id)"
            @update:model-value="toggleAgent(agent.id, $event)"
          />
          <SettingsRow v-else :title="agent.name" :note="agentNote(agent)" />
        </template>
        <div v-if="!agents.length" class="card-block">
          <p class="empty">{{ t('mcp.agentsEmpty') }}</p>
        </div>
        <SettingsRow :title="t('mcp.agentConfig')" :note="t('mcp.agentConfigNote')">
          <Button variant="outline" size="field" @click="copyConfig">
            {{ copied ? t('mcp.copied') : t('mcp.copy') }}
          </Button>
        </SettingsRow>
      </SettingsSection>

      <SettingsSection :label="t('mcp.allowed')">
        <SettingsRow
          :title="t('mcp.mode')"
          :note="canSend ? t('mcp.modeNoteSend') : t('mcp.modeNoteRead')"
        >
          <Segment
            :value="mcp.mode"
            :grow="false"
            :options="[
              { value: 'read', label: t('mcp.modeRead') },
              { value: 'send', label: t('mcp.modeSend') },
            ]"
            @pick="setMode"
          />
        </SettingsRow>
        <SettingsSwitch
          v-if="canSend"
          :title="t('mcp.ask')"
          :note="t('mcp.askNote')"
          :model-value="mcp.ask"
          @update:model-value="save({ ask: $event })"
        />
        <SettingsSwitch
          :title="t('mcp.write')"
          :note="t('mcp.writeNote')"
          :model-value="mcp.write"
          @update:model-value="save({ write: $event })"
        />
        <SettingsRow :title="t('mcp.workspaces')" :note="workspacesNote">
          <Segment
            :value="mcp.allWorkspaces ? 'all' : 'pick'"
            :grow="false"
            :options="[
              { value: 'all', label: t('mcp.workspacesAll') },
              { value: 'pick', label: t('mcp.workspacesPick') },
            ]"
            @pick="pickWorkspaces"
          />
        </SettingsRow>
        <div v-if="!mcp.allWorkspaces" class="card-block">
          <div class="chips">
            <button
              v-for="workspace in all"
              :key="workspace.id"
              type="button"
              class="chip"
              role="checkbox"
              :aria-checked="picked.includes(workspace.id)"
              :class="{ picked: picked.includes(workspace.id) }"
              @click="toggleWorkspace(workspace.id)"
            >
              <CheckMark :on="picked.includes(workspace.id)" />
              <span class="swatch" :style="{ background: tintOf(workspace.color) }"></span>
              <span class="cap-line">{{ workspaceName(workspace) }}</span>
            </button>
          </div>
        </div>
        <SettingsRow :title="t('mcp.secrets')" :note="t('mcp.secretsNote')">
          <span class="chip-static">{{ t('mcp.secretsAlways') }}</span>
        </SettingsRow>
      </SettingsSection>
    </template>

    <p v-if="failure" class="bad">{{ failure }}</p>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.pane {
  @apply flex flex-col;
  gap: 1.125rem;
}

.bad {
  @apply m-0 text-13 text-red;
}

.card-block {
  padding: 0.75rem 1rem 0.875rem;
}

.chips {
  @apply flex flex-wrap gap-2;
}

.chip {
  @apply inline-flex items-center gap-2 h-7.5 text-13 rounded-[0.4375rem] cursor-pointer;
  padding: 0 0.625rem;
  font-family: inherit;
  color: var(--text);
  background: var(--bg-inset);
  border: 1px solid var(--border-strong);
}

.chip.picked {
  background: var(--sel-card);
  border-color: var(--accent);
}

.swatch {
  @apply flex-none rounded-[0.125rem];
  width: 0.5rem;
  height: 0.5rem;
}

.chip-static {
  @apply inline-flex items-center h-6 px-2.25 text-12 rounded-md;
  color: var(--text-secondary);
  background: var(--bg-hover);
}

.empty {
  @apply m-0 text-12 text-text-tertiary;
  line-height: 1.5;
}
</style>
