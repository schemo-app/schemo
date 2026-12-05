<script setup lang="ts">
import { computed, ref } from 'vue'
import Button from '../ui/Button.vue'
import Checkbox from '../ui/Checkbox.vue'
import ManagerHeader from '../ui/ManagerHeader.vue'
import Segment from '../ui/Segment.vue'
import { domainLabel, expiryInput, expiryValue } from '../../lib/responseCookies'
import { t } from '../../i18n'
import type { JarCookie } from '../../../bindings/schemo/internal/domain'

// One cookie of the jar, written by hand. It is a copy of what the table holds — or a blank one — and
// nothing here reaches the jar until Save: the row a person is typing is a row that may never be.
const { cookie } = defineProps<{ cookie: JarCookie }>()

const emit = defineEmits<{
  (e: 'save', cookie: JarCookie): void
  (e: 'cancel'): void
  (e: 'close'): void
}>()

const fresh = computed(() => cookie.id === '')

const name = ref(cookie.name)
// A name a Set-Cookie header could not carry is not typed at all.
function typeName(input: HTMLInputElement) {
  const clean = input.value.replace(/[\s;=,]/g, '')
  if (input.value !== clean) input.value = clean
  name.value = clean
}
const value = ref(cookie.value)
// The leading dot is how far the cookie reaches; Go reads it back off this field.
const domain = ref(domainLabel(cookie.domain, cookie.hostOnly))
const path = ref(cookie.path || '/')
const expires = ref(expiryInput(cookie.expiresAt))
const sameSite = ref(cookie.sameSite || 'Lax')
const secure = ref(cookie.secure === true)
const httpOnly = ref(cookie.httpOnly === true)
const notice = ref('')

// `undefined` is text that names no instant, which the form refuses to save.
const at = computed(() => expiryValue(expires.value))

// Without a name or a domain there is nothing to save; Save waits for both.
const ready = computed(() => name.value.trim() !== '' && domain.value.trim() !== '')

const sameSites = ['Lax', 'Strict', 'None'].map((option) => ({ value: option, label: option }))

// A browser drops a SameSite=None cookie that is not Secure, so None keeps Secure on.
function pickSameSite(value: string) {
  sameSite.value = value
  if (value === 'None') secure.value = true
}

const flags = computed(() => [
  { key: 'secure', label: t('cookies.secure'), hint: t('cookies.secureHint'), on: secure.value, fixed: sameSite.value === 'None' },
  { key: 'httpOnly', label: t('cookies.httpOnly'), hint: t('cookies.httpOnlyHint'), on: httpOnly.value, fixed: false },
])

function setFlag(key: string, on: boolean) {
  if (key === 'secure') secure.value = on
  else httpOnly.value = on
}

// Where the cookie will go, read off the domain as typed: a leading dot reaches the subdomains too.
const reach = computed(() => {
  const written = domain.value.trim()
  if (!written) return t('cookies.reachNone')
  const host = written.replace(/^\./, '')
  return written.startsWith('.') ? t('cookies.reachSubdomains', { host }) : t('cookies.reachHost', { host })
})

function save() {
  const until = at.value
  if (until === undefined) {
    notice.value = t('cookies.expiryUnreadable')
    return
  }
  if (!ready.value) return
  notice.value = ''
  // How far the cookie reaches is not sent: it is the dot in the domain above, and Go reads it off
  // the field — a flag travelling beside it would be a second answer to the same question.
  emit('save', {
    ...cookie,
    name: name.value.trim(),
    value: value.value,
    domain: domain.value.trim(),
    path: path.value.trim() || '/',
    expiresAt: until,
    secure: secure.value,
    httpOnly: httpOnly.value,
    sameSite: sameSite.value,
  })
}
</script>

<template>
  <div class="pane">
    <ManagerHeader :title="fresh ? t('cookies.newCookie') : t('cookies.cookieTitle', { name: cookie.name })" @close="emit('close')" />
    <div class="pane-body">
      <div class="row">
        <label class="field">
          <span class="field-label">{{ t('cookies.name') }}</span>
          <input
            :value="name"
            class="input"
            spellcheck="false"
            autocorrect="off"
            autocapitalize="off"
            autocomplete="off"
            placeholder="session_id"
            @input="typeName($event.target as HTMLInputElement)"
          />
        </label>
        <label class="field">
          <span class="field-label">{{ t('cookies.value') }}</span>
          <input v-model="value" class="input" spellcheck="false" autocorrect="off" autocapitalize="off" autocomplete="off" />
        </label>
      </div>

      <div class="row">
        <label class="field">
          <span class="field-label">{{ t('cookies.domain') }}</span>
          <input
            v-model="domain"
            class="input"
            spellcheck="false"
            autocorrect="off"
            autocapitalize="off"
            autocomplete="off"
            :placeholder="t('cookies.domainPlaceholder')"
          />
        </label>
        <label class="field path">
          <span class="field-label">{{ t('cookies.path') }}</span>
          <input v-model="path" class="input" spellcheck="false" autocorrect="off" autocapitalize="off" autocomplete="off" placeholder="/" />
        </label>
      </div>

      <div class="row">
        <label class="field">
          <span class="field-label">{{ t('cookies.expires') }}</span>
          <input
            v-model="expires"
            class="input"
            spellcheck="false"
            autocorrect="off"
            autocapitalize="off"
            autocomplete="off"
            :placeholder="t('cookies.expiryPlaceholder')"
          />
          <span class="field-hint">{{ t('cookies.expiryHint') }}</span>
        </label>
        <div class="field same-site">
          <span class="field-label">{{ t('cookies.sameSite') }}</span>
          <Segment :options="sameSites" :value="sameSite" @pick="pickSameSite" />
        </div>
      </div>

      <div class="flags">
        <label v-for="flag in flags" :key="flag.key" class="flag" :title="flag.hint">
          <Checkbox :model-value="flag.on" :disabled="flag.fixed" @update:model-value="setFlag(flag.key, $event)" />
          <span>{{ flag.label }}</span>
          <span class="flag-hint">{{ flag.hint }}</span>
        </label>
      </div>
    </div>

    <div class="foot">
      <span class="notice" :class="{ bad: !!notice }">{{ notice || reach }}</span>
      <Button size="field" @click="emit('cancel')">{{ t('common.cancel') }}</Button>
      <Button size="field" variant="primary" :disabled="!ready" @click="save">{{ t('common.save') }}</Button>
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.pane {
  @apply flex-1 min-w-0 flex flex-col min-h-0;
}

.pane-body {
  @apply flex-1 min-h-0 overflow-y-auto flex flex-col;
  gap: 22px;
  padding: 18px 24px 24px;
}

.row {
  @apply flex items-start;
  gap: 16px;
}

.field {
  @apply flex flex-col gap-2 flex-1 min-w-0;
}

.field.path {
  @apply flex-none;
  width: 140px;
}

.field.same-site {
  @apply flex-none;
  width: 260px;
}

.field-label {
  @apply section-label;
}

.field-hint {
  @apply text-12 text-text-tertiary;
}

.input {
  @apply w-full h-8 px-2.5 rounded-lg text-13 text-text outline-none;
  font-family: var(--mono);
  background: var(--bg-panel);
  border: 1px solid var(--border-strong);
}

.input::placeholder {
  @apply text-text-tertiary;
}

.input:focus {
  border-color: var(--accent);
  box-shadow: 0 0 0 3px var(--accent-soft);
}

.flags {
  @apply flex items-center;
  gap: 20px;
}

.flag {
  @apply flex items-center gap-2 cursor-pointer text-13 text-text;
}

.flag-hint {
  @apply text-12 text-text-tertiary;
}

.foot {
  @apply flex-none flex items-center gap-2;
  min-height: 44px;
  padding: 6px 8px 6px 24px;
  border-top: 1px solid var(--border);
}

.notice {
  @apply flex-1 min-w-0 text-12 text-text-tertiary;
  line-height: 1.5;
}

.notice.bad {
  @apply text-red;
}
</style>
