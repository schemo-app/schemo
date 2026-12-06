<script setup lang="ts">
import { useTemplateRef } from 'vue'
import { useFocus } from '@vueuse/core'
import Icon from '../ui/Icon.vue'
import FileDrop from '../ui/FileDrop.vue'
import Segment from '../ui/Segment.vue'
import DialogButton from '../ui/DialogButton.vue'
import Modal from '../ui/Modal.vue'
import Spinner from '../ui/Spinner.vue'
import SpecChanges from './SpecChanges.vue'
import { useSpecReview } from '../../composables/useSpecReview'
import { fileName } from '../../lib/format'
import { t } from '../../i18n'
import { SpecKind } from '../../../bindings/schemo/internal/domain'
import { isComposing } from '../../lib/keys'

const {
  transfer, open, review, choosing, via, url, checked, takeFile, expanded, applying,
  rows, conflicted, unsaved, primary, ready,
  chooseSource, pickFile, dropFile, readUrl, commit,
} = useSpecReview()

const field = useTemplateRef<HTMLElement>('field')
useFocus(field, { initialValue: true })
</script>

<template>
  <Modal :open :title="t('spec.title')" variant="wide" @close="transfer.closeTransfer()">
    <template v-if="choosing">
      <Segment
        size="sm"
        :options="[
          { value: 'file', label: t('transfer.file') },
          { value: 'url', label: t('transfer.byUrl') },
        ]"
        :value="via"
        @pick="via = $event as 'file' | 'url'"
      />
      <FileDrop
        v-if="via === 'file'"
        as="button"
        type="button"
        class="drop"
        :disabled="!open || transfer.busy"
        @files="dropFile"
        @click="pickFile"
      >
        <span>{{ t('transfer.drop') }} <span class="drop-pick">{{ t('transfer.choose') }}</span></span>
        <span class="drop-hint">{{ t('transfer.accept.openapi') }}</span>
      </FileDrop>
      <input
        v-else
        ref="field"
        v-model="url"
        class="url"
        spellcheck="false"
        autocorrect="off"
        autocapitalize="off"
        placeholder="https://api.example.com/openapi.yaml"
        @keydown.enter="!isComposing($event) && readUrl()"
      />
    </template>

    <div v-else-if="!review" class="note">
      <Spinner aria-hidden="true" />
      {{ t('spec.loading') }}
    </div>

    <template v-else>
      <div class="file">
        <Icon
          :name="review.source.kind === SpecKind.SpecURL ? 'Link' : 'FileText'"
          :size="16"
          class="file-icon"
        />
        <div class="file-text">
          <span class="file-name">{{ fileName(review.source.location) }}</span>
          <span class="file-meta" :title="review.source.location">{{ review.source.location }}</span>
        </div>
        <button type="button" class="replace" @click="chooseSource">{{ t('transfer.replace') }}</button>
      </div>

      <SpecChanges
        v-if="rows.length"
        v-model:checked="checked"
        v-model:take-file="takeFile"
        v-model:expanded="expanded"
        :rows
        :conflicted
      />
    </template>

    <template #foot>
      <span v-if="choosing" class="foot-note">{{ t(via === 'url' ? 'spec.urlHint' : 'spec.fileHint') }}</span>
      <span v-else-if="review && !rows.length" class="foot-note">
        <Icon name="Check" :size="12" class="note-ok" />
        {{ t('spec.nothing') }}
      </span>
      <span v-else-if="rows.length && unsaved.length" class="foot-note">
        <Icon name="TriangleAlert" :size="12" class="note-warn" />
        {{ t('spec.dirty', { names: unsaved.join(', ') }) }}
      </span>
      <DialogButton @click="transfer.closeTransfer()">{{ t('transfer.cancel') }}</DialogButton>
      <DialogButton
        v-if="primary"
        primary
        class="inline-flex items-center gap-1.5"
        :disabled="!ready"
        :aria-busy="applying || undefined"
        @click="commit"
      >
        <Spinner v-if="applying" aria-hidden="true" />
        {{ primary }}
      </DialogButton>
    </template>
  </Modal>
</template>

<style scoped>
@reference "../../style.css";

.drop {
  @apply flex flex-col flex-none items-center justify-center text-center;
  height: 8.75rem;
  gap: 0.25rem;
  border-radius: 0.625rem;
  border: 1px dashed var(--border);
  background: var(--bg-panel);
  cursor: default;
}

.drop-pick {
  color: var(--accent);
}

.drop-hint {
  color: var(--text-tertiary);
  font-size: var(--text-12);
}

/* A note stands in the buttons' row, as in the app's other forms. */
.foot-note {
  @apply flex flex-1 items-center self-center min-w-0;
  gap: 0.375rem;
  color: var(--text-tertiary);
  font-size: var(--text-12);
}

.url {
  @apply w-full flex-none border-0 outline-none;
  box-sizing: border-box;
  height: 2rem;
  border-radius: 0.5rem;
  background: var(--bg-panel);
  box-shadow: inset 0 0 0 1px var(--border);
  padding: 0 0.625rem;
  color: var(--text);
  font-family: var(--mono);
  font-size: var(--text-13);
  user-select: text;
}

.url:focus {
  box-shadow: var(--ring-accent-inset);
}

.file {
  @apply flex flex-none items-center;
  gap: 0.6875rem;
  padding: 0.625rem 0.3125rem 0.625rem 0.75rem;
  border-radius: 0.625rem;
  box-shadow: inset 0 0 0 1px var(--border);
}

.file-icon {
  @apply flex-none;
  color: var(--text-secondary);
}

.file-text {
  @apply flex flex-col flex-1 min-w-0;
  gap: 0.0625rem;
}

.file-name {
  @apply font-medium truncate;
}

.file-meta {
  @apply truncate;
  color: var(--text-tertiary);
  font-size: var(--text-12);
}

.replace {
  @apply flex-none border-0 cursor-pointer;
  height: 1.625rem;
  padding: 0 0.5rem;
  border-radius: 0.375rem;
  background: transparent;
  color: var(--accent);
  font: inherit;
}

.replace:hover {
  background: var(--bg-hover);
}

.note {
  @apply flex flex-none items-center m-0;
  gap: 0.5rem;
  color: var(--text-secondary);
}

.note-ok {
  @apply flex-none text-green;
}

.note-warn {
  @apply flex-none text-orange;
}
</style>
