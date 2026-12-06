<script setup lang="ts">
import { useTemplateRef } from 'vue'
import { useFocus } from '@vueuse/core'
import { t } from '../../i18n'
import { isComposing } from '../../lib/keys'
import { useTransferStore } from '../../stores/transfer'
import type { ImportFlow, ImportVia } from '../../composables/useImportFlow'
import FileDrop from '../ui/FileDrop.vue'
import Icon from '../ui/Icon.vue'
import Segment from '../ui/Segment.vue'

// Where a format's text comes from: a file dropped or chosen, an address read on Enter, or a
// command pasted. Each shows what the read found.
const { flow } = defineProps<{ flow: ImportFlow }>()
const {
  via, vias, viaOptions, preview, url, curl, pause, accept, found, linkName, readingUrl, urlPlaceholder,
  dropPreview, pickVia, pickFile, readUrl, readFile,
} = flow

const transfer = useTransferStore()

// The address and the paste are the one thing to type on their screen: the caret is in it.
const field = useTemplateRef<HTMLElement>('field')
useFocus(field, { initialValue: true })
</script>

<template>
  <Segment
    v-if="vias.length > 1"
    :options="viaOptions"
    :value="via"
    @pick="pickVia($event as ImportVia)"
  />

  <template v-if="via === 'file'">
    <FileDrop
      v-if="!preview"
      as="button"
      type="button"
      class="drop"
      :disabled="!transfer.importOpen || transfer.busy"
      @files="readFile"
      @click="pickFile"
    >
      <span>
        {{ t('transfer.drop') }} <span class="drop-pick">{{ t('transfer.choose') }}</span>
      </span>
      <span class="drop-hint">{{ accept }}</span>
    </FileDrop>
    <div v-else class="file">
      <Icon name="FileText" :size="16" class="file-icon" />
      <div class="file-text">
        <span class="file-name">{{ preview.file }}</span>
        <span class="file-meta">{{ found }}</span>
      </div>
      <button type="button" class="replace" @click="dropPreview()">
        {{ t('transfer.replace') }}
      </button>
    </div>
  </template>

  <template v-else-if="via === 'url'">
    <input
      v-model="url"
      ref="field"
      class="url"
      spellcheck="false"
      autocorrect="off"
      autocapitalize="off"
      :placeholder="urlPlaceholder"
      @input="dropPreview()"
      @keydown.enter="!isComposing($event) && readUrl()"
    />
    <div v-if="readingUrl" class="file linked" :title="t('transfer.loadingFile')">
      <span class="sk sk-icon"></span>
      <div class="sk-lines">
        <span class="sk sk-name"></span>
        <span class="sk sk-meta"></span>
      </div>
    </div>
    <div v-else-if="preview" class="file linked">
      <Icon name="FileText" :size="16" class="file-icon" />
      <div class="file-text">
        <span class="file-name">{{ linkName }}</span>
        <span class="file-meta">{{ found }}</span>
      </div>
    </div>
  </template>

  <textarea
    v-else
    v-model="curl"
    ref="field"
    class="paste"
    spellcheck="false"
    autocorrect="off"
    autocapitalize="off"
    placeholder="curl https://api.example.com/v1/products"
    @input="pause.start()"
  ></textarea>

</template>

<style scoped>
@reference "../../style.css";

.drop {
  @apply flex flex-col items-center justify-center text-center;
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

.file {
  @apply flex items-center;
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
  color: var(--text-tertiary);
  font-size: var(--text-12);
}

.file.linked {
  padding-inline-end: 0.75rem;
}

.sk-icon {
  width: 1rem;
  height: 1rem;
  border-radius: 0.25rem;
}

.sk-lines {
  @apply flex flex-col flex-1 min-w-0;
  gap: 0.375rem;
}

.sk-name {
  width: 42%;
  height: 0.625rem;
  border-radius: 0.3125rem;
}

.sk-meta {
  width: 28%;
  height: 0.5rem;
  border-radius: 0.25rem;
}

.replace {
  @apply flex-none border-0 cursor-pointer;
  height: 1.75rem;
  padding: 0 0.5rem;
  border-radius: 0.4375rem;
  background: transparent;
  color: var(--accent);
  font: inherit;
}

.replace:hover {
  background: var(--bg-hover);
}

.url,
.paste {
  @apply w-full border-0 outline-none;
  box-sizing: border-box;
  border-radius: 0.5rem;
  background: var(--bg-panel);
  box-shadow: inset 0 0 0 1px var(--border);
  padding: 0 0.625rem;
  color: var(--text);
  font-family: var(--mono);
  font-size: var(--text-13);
  user-select: text;
}

.url {
  height: 2rem;
}

.paste {
  @apply resize-none;
  height: 9.375rem;
  padding: 0.5625rem 0.625rem;
  line-height: 1.55;
}

.url:focus,
.paste:focus {
  box-shadow: var(--ring-accent-inset);
}
</style>
