<script setup lang="ts">
import { computed, ref } from 'vue'
import ClientCertificateSheet from './ClientCertificateSheet.vue'
import SettingsRow from './SettingsRow.vue'
import Button from '../ui/Button.vue'
import Icon from '../ui/Icon.vue'
import IconButton from '../ui/IconButton.vue'
import Switch from '../ui/Switch.vue'
import type { ClientCertificate } from '../../../bindings/schemo/internal/domain'
import { useSetting, useSettings } from '../../composables/useSettings'
import { useSheetNotice } from '../../composables/useSheetNotice'
import { t } from '../../i18n'
import { fileName } from '../../lib/format'

// The certificates this device shows to servers that ask for one, a row for each host.
const { saveClientCertificate, removeClientCertificate } = useSettings()
const { withNotice } = useSheetNotice()

const certificates = useSetting('certificates')
const entries = computed(() => certificates.value.clients ?? [])

const editing = ref<ClientCertificate | null>(null)

function add() {
  editing.value = { id: '', host: '', file: '', keyFile: '', passphraseId: '', enabled: true }
}

const files = (entry: ClientCertificate) => [entry.file, entry.keyFile].filter(Boolean).map(fileName).join(' · ')
</script>

<template>
  <SettingsRow :title="t('settings.certificates.clients')" :note="t('settings.certificates.clientsNote')">
    <Button size="field" @click="add">{{ t('settings.certificates.addClient') }}</Button>
  </SettingsRow>
  <SettingsRow v-for="entry in entries" :key="entry.id" :title="entry.host" :note="files(entry)">
    <IconButton :hint="t('settings.certificates.editClient', { host: entry.host })" @click="editing = entry">
      <Icon name="Pencil" :size="14" />
    </IconButton>
    <IconButton
      :hint="t('settings.certificates.removeClient', { host: entry.host })"
      @click="withNotice(() => removeClientCertificate(entry.id))"
    >
      <Icon name="Trash2" :size="14" />
    </IconButton>
    <Switch
      :model-value="entry.enabled"
      :aria-label="t('settings.certificates.useClient', { host: entry.host })"
      @update:model-value="withNotice(() => saveClientCertificate({ ...entry, enabled: !!$event }))"
    />
  </SettingsRow>
  <ClientCertificateSheet v-if="editing" :entry="editing" @close="editing = null" />
</template>
