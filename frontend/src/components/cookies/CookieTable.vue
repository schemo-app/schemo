<script setup lang="ts">
import Icon from '../ui/Icon.vue'
import IconButton from '../ui/IconButton.vue'
import RowCreate from '../ui/RowCreate.vue'
import { useCookiesStore } from '../../stores/cookies'
import { useWorkspacesStore } from '../../stores/workspaces'
import { expiryInput, expiryLabel } from '../../lib/responseCookies'
import { t } from '../../i18n'
import type { JarCookie } from '../../../bindings/schemo/internal/domain'
import { isComposing } from '../../lib/keys'

// The cookies of the domain on screen, laid out like a variables table: the name and the value are
// typed in place, and the path, the expiry and the flags wait behind the pencil, in the form.
const cookies = useCookiesStore()
const workspaces = useWorkspacesStore()

// A name a Set-Cookie header could not carry is not typed at all.
const cookieName = (text: string) => text.replace(/[\s;=,]/g, '')

function commit(cookie: JarCookie, field: 'name' | 'value', input: HTMLInputElement) {
  const typed = field === 'name' ? cookieName(input.value) : input.value
  if (field === 'name' && !typed) {
    input.value = cookie.name
    return
  }
  if (typed !== cookie[field]) void cookies.change(cookie, { [field]: typed })
}

function restore(cookie: JarCookie, field: 'name' | 'value', input: HTMLInputElement) {
  input.value = cookie[field]
  input.blur()
}

function expiry(cookie: JarCookie) {
  if (!cookie.expiresAt) return { text: t('cookies.session'), hint: t('cookies.sessionHint'), tone: 'quiet' }
  if (cookie.expiresAt < Date.now()) return { text: t('cookies.expired'), hint: expiryInput(cookie.expiresAt), tone: 'warn' }
  return { text: expiryLabel(cookie.expiresAt), hint: expiryInput(cookie.expiresAt), tone: '' }
}
</script>

<template>
  <div class="cookie-table">
    <div class="grid head">
      <span>{{ t('cookies.name') }}</span>
      <span>{{ t('cookies.value') }}</span>
      <span>{{ t('cookies.expires') }}</span>
    </div>

    <div v-for="cookie in cookies.rows" :key="cookie.id" class="grid row">
      <input
        v-for="field in (['name', 'value'] as const)"
        :key="field"
        class="cell"
        :value="cookie[field]"
        :placeholder="t(field === 'name' ? 'cookies.name' : 'cookies.value')"
        :aria-label="t(field === 'name' ? 'cookies.name' : 'cookies.value')"
        :readonly="!workspaces.canWrite"
        spellcheck="false"
        autocorrect="off"
        autocapitalize="off"
        @change="commit(cookie, field, $event.target as HTMLInputElement)"
        @keydown.enter="!isComposing($event) && ($event.target as HTMLInputElement).blur()"
        @keydown.esc.stop.prevent="restore(cookie, field, $event.target as HTMLInputElement)"
      />
      <span class="expiry" :class="expiry(cookie).tone" :title="expiry(cookie).hint">{{ expiry(cookie).text }}</span>
      <span class="actions">
        <IconButton size="md" :hint="t('cookies.edit')" :disabled="!workspaces.canWrite" @click="cookies.edit(cookie)">
          <Icon name="Pencil" :size="14" />
        </IconButton>
        <IconButton size="md" class="remove" :hint="t('cookies.remove')" :disabled="!workspaces.canWrite" @click="cookies.remove(cookie.id)">
          <Icon name="X" :size="14" />
        </IconButton>
      </span>
    </div>

    <RowCreate
      v-if="workspaces.canWrite"
      :key="cookies.domain"
      :create="(name, value) => cookies.add(cookieName(name), value)"
      :name-placeholder="t('cookies.name')"
      :value-placeholder="t('cookies.value')"
      :lead="false"
    />
  </div>
</template>

<style scoped>
@reference "../../style.css";

/* The variables table's columns without its checkbox: nothing here is switched off, so the names
   start in line with the section's label. */
.cookie-table {
  --row-columns: minmax(120px, 0.8fr) minmax(0, 1.4fr) 140px 76px;
}

.grid {
  display: grid;
  grid-template-columns: var(--row-columns);
  align-items: center;
}

.head {
  height: 28px;
  font-size: var(--text-12);
  color: var(--text-tertiary);
}

.row {
  height: 32px;
  margin: 0 -8px;
  padding: 0 8px;
  border-radius: 0.5rem;
}

.row:hover,
.row:focus-within {
  background: var(--bg-hover);
}

.cell {
  @apply w-full min-w-0 h-8 border-0 bg-transparent outline-none text-text;
  padding: 0 12px 0 0;
  font-family: var(--mono);
  font-size: var(--text-13);
  caret-color: var(--accent);
}

.cell + .cell {
  mask-image: linear-gradient(to right, #000 calc(100% - 24px), transparent);
}

.cell:focus {
  mask-image: none;
}

.cell::placeholder {
  @apply text-text-tertiary;
}

.expiry {
  @apply min-w-0 overflow-hidden text-ellipsis whitespace-nowrap text-13 text-text-secondary;
  padding-inline-end: 8px;
}

.expiry.quiet {
  @apply text-text-tertiary;
}

.expiry.warn {
  color: var(--orange);
}

.actions {
  @apply flex items-center justify-end text-text-tertiary;
  gap: 2px;
}

.actions :deep(.remove:hover) {
  @apply text-red;
}
</style>
