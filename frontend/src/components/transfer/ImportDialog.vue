<script setup lang="ts">
import { t } from '../../i18n'
import { useTransferStore } from '../../stores/transfer'
import { IMPORT_SOURCES, useImportFlow } from '../../composables/useImportFlow'
import DialogButton from '../ui/DialogButton.vue'
import Icon from '../ui/Icon.vue'
import Modal from '../ui/Modal.vue'
import Spinner from '../ui/Spinner.vue'
import ImportSourceInput from './ImportSourceInput.vue'
import ImportWorkspacePicker from './ImportWorkspacePicker.vue'
import TransferField from './TransferField.vue'
import TransferRow from './TransferRow.vue'

// The import: the list of sources, then the chosen source's screen with the place it lands.
const transfer = useTransferStore()
const flow = useImportFlow()
const { source, target, targets, title, nameOf, hintOf, ready, importing, primaryLabel, open, back, commit } = flow
</script>

<template>
  <Modal :open="transfer.importOpen" :title @close="transfer.closeTransfer()">
    <template v-if="source" #lead>
      <button type="button" class="back" :title="t('transfer.back')" @click="back">
        <Icon name="ChevronLeft" :size="14" />
      </button>
    </template>

    <div v-if="!source" class="-mx-2.5 flex flex-col">
      <TransferRow
        v-for="row in IMPORT_SOURCES"
        :key="row.id"
        :mark="row.mark"
        :name="nameOf(row.id)"
        :hint="hintOf(row.id)"
        @click="open(row)"
      />
    </div>

    <template v-else-if="source === 'ws'">
      <ImportWorkspacePicker :flow />
      <TransferField v-model="target" :label="t('transfer.where')" :options="targets" />
    </template>

    <template v-else>
      <ImportSourceInput :flow />
      <TransferField v-model="target" :label="t('transfer.where')" :options="targets" />
    </template>

    <template v-if="source" #foot>
      <DialogButton @click="transfer.closeTransfer()">{{ t('transfer.cancel') }}</DialogButton>
      <DialogButton
        primary
        class="inline-flex items-center gap-1.5"
        :disabled="!ready"
        :aria-busy="importing || undefined"
        @click="commit"
      >
        <Spinner v-if="importing" aria-hidden="true" />
        {{ primaryLabel }}
      </DialogButton>
    </template>
  </Modal>
</template>

<style scoped>
@reference "../../style.css";

.back {
  @apply flex items-center justify-center flex-none border-0 cursor-pointer;
  width: 1.75rem;
  height: 1.75rem;
  margin-inline-start: -0.5rem;
  border-radius: 0.4375rem;
  background: transparent;
  color: var(--text-secondary);
}

.back:hover {
  background: var(--bg-hover);
}
</style>
