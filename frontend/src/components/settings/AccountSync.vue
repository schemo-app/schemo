<script setup lang="ts">
import { computed } from 'vue'
import SettingsRow from './SettingsRow.vue'
import SettingsSection from './SettingsSection.vue'
import Spinner from '../ui/Spinner.vue'
import Button from '../ui/Button.vue'
import Switch from '../ui/Switch.vue'
import { useAccount } from '../../composables/useAccount'
import { describeFailure, t } from '../../i18n'
import { useSyncStore } from '../../stores/sync'
import { useSyncStatus } from '../../composables/useAppEvents'
import { useSetting, useSettings } from '../../composables/useSettings'
import { useSyncSummary } from '../../composables/useSyncSummary'

const sync = useSyncStore()
const { failure } = useAccount()
const { save } = useSettings()

useSyncStatus()

const { off, linkedWorkspaces, syncRow } = useSyncSummary()

// What the switch does, in one line: the status above already says where syncing stands, so this
// note is about the switch itself.
const syncNote = computed(() => (off.value ? t('sync.toggleOff') : t('sync.toggleOn')))

// The switch is one call, and what it answers is what is drawn: the engine is the side that knows
// whether a workspace was paused, and a window that decided it on its own would be a second answer.
function toggleSync(on: boolean): void {
  void (on ? sync.resume() : sync.pause())
}

// What of this device may leave it. The engine reads the answer before its next push, so a change
// lands in the round that follows rather than in one already on its way.
const scopes = useSetting('syncScopes')

async function setScope(patch: { runs?: boolean; secrets?: boolean }): Promise<void> {
  failure.value = ''
  try {
    await save({ syncScopes: patch })
  } catch (error) {
    failure.value = describeFailure(error)
  }
}
</script>

<template>
  <SettingsSection :label="t('account.sync')">
    <!-- The one coloured line: where syncing stands, with the one thing worth doing about it. -->
    <div class="card-block status" :class="syncRow.tone">
      <span class="status-glyph">
        <Spinner v-if="syncRow.tone === 'run'" class="text-accent" />
        <span v-else class="dot"></span>
      </span>
      <span class="status-text">
        <span class="status-title">{{ syncRow.title }}</span>
        <span v-if="syncRow.note" class="status-note">{{ syncRow.note }}</span>
      </span>
      <Button v-if="syncRow.action" variant="outline" size="field" @click="syncRow.act()">
        {{ syncRow.action }}
      </Button>
    </div>
    <SettingsRow :title="t('sync.thisDevice')" :note="syncNote">
      <Switch
        :model-value="!off"
        :aria-label="t('sync.thisDevice')"
        :disabled="!linkedWorkspaces.length"
        @update:model-value="toggleSync(!!$event)"
      />
    </SettingsRow>
    <!-- What of this device is allowed out, drawn only while anything leaves it at all: the two
         answers are about a sync that is on. -->
    <SettingsRow v-if="!off" :title="t('account.syncRuns')" :note="t('account.syncRunsNote')">
      <Switch
        :model-value="scopes.runs"
        :aria-label="t('account.syncRuns')"
        @update:model-value="setScope({ runs: !!$event })"
      />
    </SettingsRow>
    <SettingsRow
      v-if="!off"
      :title="t('account.syncSecrets')"
      :note="scopes.secrets ? t('account.syncSecretsOn') : t('account.syncSecretsOff')"
    >
      <Switch
        :model-value="scopes.secrets"
        :aria-label="t('account.syncSecrets')"
        @update:model-value="setScope({ secrets: !!$event })"
      />
    </SettingsRow>
  </SettingsSection>
</template>

<style scoped>
@reference "../../style.css";

.status {
  @apply flex items-center gap-3;
  padding: 0.875rem 1rem;
}

.status.run,
.status.down {
  color: var(--text);
}

.status.down .status-glyph {
  color: var(--orange);
}

.status.bad {
  color: var(--red-text);
  background: color-mix(in srgb, var(--red-text) 10%, transparent);
}

.status.warn {
  color: var(--orange-text);
  background: color-mix(in srgb, var(--orange-text) 12%, transparent);
}

.status.ok {
  color: var(--green-text);
}

.status-glyph {
  @apply flex-none inline-flex items-center justify-center;
  width: 1.125rem;
  height: 1.125rem;
}

.dot {
  @apply block rounded-full;
  width: 0.5rem;
  height: 0.5rem;
  background: currentColor;
}

.status-text {
  @apply flex-1 min-w-0 flex flex-col;
  gap: 0.125rem;
}

.status-title {
  @apply text-14 font-semibold;
}

.status-note {
  @apply text-12 truncate;
  color: color-mix(in srgb, currentColor 72%, var(--text));
}

.status.quiet .status-title,
.status.quiet .status-note {
  color: var(--text-secondary);
}
</style>
