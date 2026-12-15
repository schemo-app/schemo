<script setup lang="ts">
import { computed, ref } from 'vue'
import { Browser } from '@wailsio/runtime'
import SettingsRow from './SettingsRow.vue'
import SettingsSection from './SettingsSection.vue'
import SettingsStatus from './SettingsStatus.vue'
import SettingsSwitch from './SettingsSwitch.vue'
import Segment from '../ui/Segment.vue'
import ChipField from './ChipField.vue'
import Button from '../ui/Button.vue'
import Icon from '../ui/Icon.vue'
import type { CaptureFilters } from '../../../bindings/schemo/internal/domain'
import { useFailure } from '../../composables/useFailure'
import { useSetting, useSettings } from '../../composables/useSettings'
import { t } from '../../i18n'
import { captureRules } from '../../lib/captureFilters'
import { EXTENSION_STORES } from '../../lib/extensions'
import { useExtensionStatus } from '../../composables/useExtensionStatus'
import { metaLine } from '../../lib/format'

// The extension carries the switches out, so each is saved and sent in the same click.

const { save } = useSettings()

const { failure, run } = useFailure()

const { isConnected, browser, version, tabCount, isPaused } = useExtensionStatus()

const statusTitle = computed(() =>
  isConnected.value
    ? metaLine(t('extension.connected'), browser.value)
    : t('extension.none')
)

const statusNote = computed(() => {
  if (!isConnected.value) return t('extension.noneNote')
  if (isPaused.value) return t('extension.paused')
  const capture = tabCount.value
    ? t('extension.capturing', { tabs: t('counts.tabs', { n: tabCount.value }) })
    : t('extension.idle')
  return metaLine(version.value ? t('extension.version', { version: version.value }) : '', capture)
})

function openInstall(url: string): void {
  void Browser.OpenURL(url)
}

const extension = useSetting('extension')

function setAutoConnect(on: boolean): void {
  void saveExtension({ autoConnect: on })
}

function setRememberTabs(on: boolean): void {
  void saveExtension({ rememberTabs: on })
}

// One click, one save and one frame to the extension; a refusal lands under the rows it was about.
async function saveExtension(patch: { autoConnect?: boolean; rememberTabs?: boolean }): Promise<void> {
  await run(() => save({ extension: patch }))
}

// An empty host list means every site, so "only the list" before the first host is held here and
// not saved.
const filters = useSetting('captureFilters')
const picking = ref(false)
const listed = computed(() => picking.value || (filters.value.hosts ?? []).length > 0)

async function saveFilters(patch: Partial<CaptureFilters>): Promise<void> {
  await run(() => save({ captureFilters: patch }))
}

function pickHosts(value: string): void {
  if (value === 'list') {
    // The field is what picking the list is for; the list itself is saved with its first host.
    picking.value = true
    return
  }
  // "Every site" is the list emptied, and an emptied list is what goes out with it.
  picking.value = false
  void saveFilters({ hosts: [] })
}

function setHosts(hosts: string[]): void {
  // A list emptied by hand goes back to every site: the two are one state in the filters.
  if (!hosts.length) picking.value = false
  void saveFilters({ hosts })
}
</script>

<template>
  <div class="pane">
    <!-- Where the extension stands: a dot, and what it is. The ways to get it are offered here and
         only here — an extension nobody has is a thing to install, not to connect. -->
    <SettingsStatus :title="statusTitle" :note="statusNote" :lamp="isConnected ? 'live' : 'off'">
      <span v-if="!isConnected" class="get">
        <Button
          v-for="store in EXTENSION_STORES"
          :key="store.name"
          variant="outline"
          size="field"
          @click="openInstall(store.url)"
        >
          {{ store.name }}
          <Icon name="ArrowUpRight" :size="10" :stroke-width="2.2" />
        </Button>
      </span>
    </SettingsStatus>

    <SettingsSection :label="t('extension.connection')">
      <SettingsSwitch
        :title="t('extension.autoConnect')"
        :note="t('extension.autoConnectNote')"
        :model-value="extension.autoConnect"
        @update:model-value="setAutoConnect($event)"
      />
      <SettingsSwitch
        :title="t('extension.rememberTabs')"
        :note="t('extension.rememberTabsNote')"
        :model-value="extension.rememberTabs"
        @update:model-value="setRememberTabs($event)"
      />
    </SettingsSection>

    <SettingsSection :label="t('extension.filters')">
      <SettingsRow
        :title="t('extension.hosts')"
        :note="listed ? t('extension.hostsListNote') : t('extension.hostsAllNote')"
      >
        <Segment
          :value="listed ? 'list' : 'all'"
          :grow="false"
          :options="[
            { value: 'all', label: t('extension.hostsAll') },
            { value: 'list', label: t('extension.hostsList') },
          ]"
          @pick="pickHosts"
        />
      </SettingsRow>
      <div v-if="listed" class="card-block hosts">
        <ChipField
          :values="filters.hosts ?? []"
          :placeholder="t('extension.hostsPlaceholder')"
          @change="setHosts"
        />
      </div>
      <SettingsSwitch
        v-for="rule in captureRules()"
        :key="rule.key"
        :title="rule.title"
        :note="rule.note"
        :model-value="filters[rule.key]"
        @update:model-value="saveFilters({ [rule.key]: $event })"
      />
    </SettingsSection>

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

.get {
  @apply flex-none flex items-center gap-2;
}

.hosts {
  padding: 0.625rem 1rem 0.75rem;
}
</style>
