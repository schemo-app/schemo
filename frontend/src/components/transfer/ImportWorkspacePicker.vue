<script setup lang="ts">
import { t } from '../../i18n'
import type { ImportFlow } from '../../composables/useImportFlow'
import TransferCheck from './TransferCheck.vue'
import TransferField from './TransferField.vue'

// Importing from another workspace: which workspace, and which of its collections.
const { flow } = defineProps<{ flow: ImportFlow }>()
const { workspace, workspaceOptions, picked, pickWorkspace, toggle } = flow
</script>

<template>
  <TransferField
    :label="t('transfer.workspace')"
    :model-value="workspace?.id ?? ''"
    :options="workspaceOptions"
    @update:model-value="pickWorkspace"
  />

  <TransferField :label="t('transfer.collections')">
    <div class="-mx-2.5 flex flex-col">
      <button
        v-for="one in workspace?.collections ?? []"
        :key="one.id"
        type="button"
        class="coll"
        role="checkbox"
        :aria-checked="!!picked[one.id]"
        @click="toggle(one.id)"
      >
        <TransferCheck :on="!!picked[one.id]" />
        <span class="cname">{{ one.name }}</span>
        <span class="ccount">{{ t('counts.requests', one.requests) }}</span>
      </button>
    </div>
  </TransferField>

</template>

<style scoped>
@reference "../../style.css";

.coll {
  @apply flex items-center w-full border-0 bg-transparent text-start;
  height: 2.25rem;
  gap: 0.625rem;
  padding: 0 0.625rem;
  border-radius: 0.5625rem;
  cursor: default;
}

.coll:hover {
  background: var(--bg-hover);
}

.cname {
  @apply flex-1 min-w-0 font-medium;
}

.ccount {
  @apply flex-none;
  color: var(--text-tertiary);
  font-size: var(--text-12);
}
</style>
