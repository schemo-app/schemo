<script setup lang="ts">
import { computed, reactive, ref, useId, useTemplateRef, watch } from 'vue'
import Button from '../ui/Button.vue'
import DialogButton from '../ui/DialogButton.vue'
import Input from '../ui/Input.vue'
import Modal from '../ui/Modal.vue'
import type { ClientCertificate } from '../../../bindings/schemo/internal/domain'
import { useSettings } from '../../composables/useSettings'
import { t, type MessageKey } from '../../i18n'
import { failureMessage } from '../../lib/calls'
import { isComposing } from '../../lib/keys'

// One client certificate: which host it is for, where its files are and what opens them. Go tries the
// files before it saves, so what is wrong with them is said here and not at the next request.
const { entry } = defineProps<{ entry: ClientCertificate }>()
const emit = defineEmits<{ close: [] }>()

const { saveClientCertificate, pickClientCertificate } = useSettings()

const draft = reactive({ ...entry })
const passphrase = ref('')
const kept = ref(entry.passphraseId !== '')
const refusal = ref('')
const saving = ref(false)
const id = useId()

// The dialog would start on its close button; the field is there only once the dialog is drawn.
const hostField = useTemplateRef<{ focus: () => void }>('hostField')
watch(hostField, (field) => field?.focus(), { flush: 'post' })

const ready = computed(() => draft.host.trim() !== '' && draft.file.trim() !== '' && !saving.value)

const fields: { key: 'file' | 'keyFile'; label: MessageKey; note: MessageKey }[] = [
  { key: 'file', label: 'settings.certificates.clientFile', note: 'settings.certificates.clientFileNote' },
  { key: 'keyFile', label: 'settings.certificates.clientKey', note: 'settings.certificates.clientKeyNote' },
]

async function attempt(call: () => Promise<unknown>): Promise<boolean> {
  try {
    await call()
    refusal.value = ''
    return true
  } catch (error) {
    refusal.value = failureMessage(error) ?? ''
    return false
  }
}

function choose(key: 'file' | 'keyFile', label: MessageKey) {
  void attempt(async () => {
    draft[key] = (await pickClientCertificate(t(label))) || draft[key]
  })
}

// Enter in a field saves; on a button it presses the button.
function submit(event: KeyboardEvent) {
  if (event.target instanceof HTMLInputElement && !isComposing(event)) void save()
}

async function save() {
  if (!ready.value) return
  saving.value = true
  const changed = { ...draft, host: draft.host.trim(), file: draft.file.trim(), keyFile: draft.keyFile.trim() }
  // Nothing typed keeps the saved passphrase, unless it was dropped.
  const saved = await attempt(() => saveClientCertificate(changed, passphrase.value || (kept.value ? null : '')))
  saving.value = false
  if (saved) emit('close')
}
</script>

<template>
  <Modal
    open
    :title="t('settings.certificates.clientTitle')"
    :description="t('settings.certificates.clientSub')"
    @close="emit('close')"
  >
    <div class="fields" @keydown.enter="submit">
      <div class="field">
        <label class="label" :for="`${id}-host`">{{ t('settings.certificates.clientHost') }}</label>
        <Input
          :id="`${id}-host`"
          ref="hostField"
          v-model="draft.host"
          mono
          spellcheck="false"
          autocorrect="off"
          autocapitalize="off"
          placeholder="api.example.com"
          :aria-describedby="`${id}-host-note`"
        />
        <span :id="`${id}-host-note`" class="note">{{ t('settings.certificates.clientHostNote') }}</span>
      </div>

      <div v-for="{ key, label, note } in fields" :key class="field">
        <label class="label" :for="`${id}-${key}`">{{ t(label) }}</label>
        <span class="line">
          <Input
            :id="`${id}-${key}`"
            v-model="draft[key]"
            class="grow"
            spellcheck="false"
            autocorrect="off"
            autocapitalize="off"
            :title="draft[key]"
            :aria-describedby="`${id}-${key}-note`"
          />
          <Button
            size="field"
            :aria-label="`${t('settings.certificates.clientChoose')}: ${t(label)}`"
            @click="choose(key, label)"
          >
            {{ t('settings.certificates.clientChoose') }}
          </Button>
        </span>
        <span :id="`${id}-${key}-note`" class="note">{{ t(note) }}</span>
      </div>

      <div class="field">
        <label class="label" :for="`${id}-passphrase`">{{ t('settings.certificates.clientPassphrase') }}</label>
        <span class="line">
          <Input
            :id="`${id}-passphrase`"
            v-model="passphrase"
            class="grow"
            type="password"
            autocomplete="off"
            :placeholder="kept ? t('settings.certificates.clientPassphraseSet') : ''"
            :aria-describedby="`${id}-passphrase-note`"
          />
          <Button v-if="kept" size="field" @click="kept = false">
            {{ t('settings.certificates.clientForget') }}
          </Button>
        </span>
        <span :id="`${id}-passphrase-note`" class="note">{{ t('settings.certificates.clientPassphraseNote') }}</span>
      </div>

      <p v-if="refusal" class="refusal" role="alert">{{ refusal }}</p>
    </div>

    <template #foot>
      <DialogButton @click="emit('close')">{{ t('common.cancel') }}</DialogButton>
      <DialogButton primary :disabled="!ready" @click="save">{{ t('common.save') }}</DialogButton>
    </template>
  </Modal>
</template>

<style scoped>
@reference "../../style.css";

.fields {
  @apply flex flex-col;
  gap: 0.875rem;
}

.field {
  @apply flex flex-col;
  gap: 0.25rem;
}

.label {
  @apply text-12 text-text-secondary;
}

.line {
  @apply flex items-center gap-2;
}

.grow {
  @apply flex-1 min-w-0;
}

.note {
  @apply text-12 text-text-tertiary;
}

.refusal {
  @apply m-0 text-13;
  color: var(--red-text);
  line-height: 1.5;
}
</style>
