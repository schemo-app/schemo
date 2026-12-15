<script setup lang="ts">
import { useTemplateRef } from 'vue'
import { useFocus } from '@vueuse/core'
import { isComposing } from '../../lib/keys'
import { useTransferStore } from '../../stores/transfer'
import type { ImportFlow, ImportVia } from '../../composables/useImportFlow'
import TransferDrop from './TransferDrop.vue'
import TransferFile from './TransferFile.vue'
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
    <TransferDrop
      v-if="!preview"
      :hint="accept"
      :disabled="!transfer.importOpen || transfer.busy"
      @files="readFile"
      @pick="pickFile"
    />
    <TransferFile v-else :name="preview.file" :meta="found" replaceable @replace="dropPreview()" />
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
    <TransferFile v-if="readingUrl || preview" :loading="readingUrl" :name="linkName" :meta="found" />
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
