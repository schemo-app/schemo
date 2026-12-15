<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { RadioGroupItem, RadioGroupRoot } from 'reka-ui'
import Icon from '../ui/Icon.vue'
import DialogButton from '../ui/DialogButton.vue'
import CheckMark from '../ui/CheckMark.vue'
import TransferField from './TransferField.vue'
import TransferRow from './TransferRow.vue'
import Modal from '../ui/Modal.vue'
import { useCollectionsStore } from '../../stores/collections'
import { useTransferStore } from '../../stores/transfer'
import { findCollection, requestCount, walkTree } from '../../lib/collectionTree'
import { t } from '../../i18n'

const FORMATS = [
  { id: 'schemo', mark: 'logo' },
  { id: 'postman', mark: 'FileText' },
  { id: 'openapi', mark: 'FileText' },
  { id: 'insomnia', mark: 'FileText' },
  { id: 'curl', mark: 'SquareCode' },
] as const

type ExportFormat = (typeof FORMATS)[number]['id']

const transfer = useTransferStore()
const collections = useCollectionsStore()

const format = ref<ExportFormat>('schemo')
const colId = ref('')
const secrets = ref(false)

// A target fixes the collection and the title; otherwise the picker stands open.
const fixed = computed(() => transfer.exportTarget !== '')
const chosen = computed(() => findCollection(collections.tree, colId.value))
const requests = computed(() => (chosen.value ? requestCount(chosen.value) : 0))
// OpenAPI carries authorization schemes only, so the checkbox says nothing there.
const carried = computed(() => secrets.value && format.value !== 'openapi')

const title = computed(() =>
  fixed.value ? t('transfer.exportOf', { name: chosen.value?.name ?? '' }) : t('transfer.export')
)

const options = computed(() =>
  Array.from(walkTree(collections.tree), ({ collection }) => ({ id: collection.id, label: collection.name }))
)

// Every open starts over: the first format, and the first collection where the dialog picks one.
watch(
  () => transfer.exportOpen,
  (open) => {
    if (!open) return
    format.value = 'schemo'
    secrets.value = false
    colId.value = transfer.exportTarget || options.value[0]?.id || ''
  },
  { immediate: true }
)

const formatName = (id: ExportFormat) => t(`transfer.exportName.${id}`)
const formatHint = (id: ExportFormat) => t(`transfer.exportHint.${id}`)

function toggleSecrets() {
  if (format.value === 'openapi') return
  secrets.value = !secrets.value
}

async function copyAs() {
  const exported = await transfer.exportText(colId.value, format.value, carried.value)
  if (!exported) return
  await transfer.copy(
    exported.text ?? '',
    t('transfer.copiedAs', { name: chosen.value?.name ?? '', format: formatName(format.value) }),
    exported.authLeftOut
  )
  transfer.closeTransfer()
}

async function primary() {
  if (format.value === 'curl') {
    const text = await transfer.curlText(colId.value, carried.value)
    if (text === null) return
    await transfer.copy(text, t('transfer.copiedCurl', { n: t('counts.commands', requests.value) }))
    transfer.closeTransfer()
    return
  }
  if (await transfer.exportSave(colId.value, format.value, carried.value)) transfer.closeTransfer()
}
</script>

<template>
  <Modal :open="transfer.exportOpen" :title @close="transfer.closeTransfer()">
    <TransferField v-if="!fixed" v-model="colId" :label="t('transfer.collection')" :options />

    <TransferField :label="fixed ? '' : t('transfer.format')">
      <RadioGroupRoot
        class="formats"
        :model-value="format"
        :aria-label="t('transfer.format')"
        @update:model-value="format = $event as ExportFormat"
      >
        <RadioGroupItem v-for="row in FORMATS" :key="row.id" :value="row.id" as-child>
          <TransferRow
            :mark="row.mark"
            :name="formatName(row.id)"
            :hint="formatHint(row.id)"
            :active="row.id === format"
          >
            <span class="slot">
              <Icon v-if="row.id === format" name="Check" :size="12" />
            </span>
          </TransferRow>
        </RadioGroupItem>
      </RadioGroupRoot>
    </TransferField>

    <button
      type="button"
      class="secrets"
      role="checkbox"
      :aria-checked="carried"
      :disabled="format === 'openapi'"
      @click="toggleSecrets"
    >
      <CheckMark :on="carried" />
      <span>{{ t('transfer.secrets') }}</span>
    </button>

    <template #foot>
      <DialogButton @click="transfer.closeTransfer()">{{ t('transfer.cancel') }}</DialogButton>
      <DialogButton v-if="format !== 'curl'" @click="copyAs">{{ t('transfer.copy') }}</DialogButton>
      <DialogButton primary @click="primary">
        {{ format === 'curl' ? t('transfer.copy') : t('transfer.save') }}
      </DialogButton>
    </template>
  </Modal>
</template>

<style scoped>
@reference "../../style.css";

.formats {
  @apply flex flex-col -mx-2.5;
}

.slot {
  @apply flex justify-center flex-none;
  width: 0.875rem;
  color: var(--accent);
}

.secrets {
  @apply flex items-center;
  gap: 0.5625rem;
  cursor: default;
}

.secrets:disabled {
  opacity: 0.5;
}
</style>
