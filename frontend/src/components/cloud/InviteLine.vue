<script setup lang="ts">
import { computed, ref } from 'vue'
import type { Role } from '../../../bindings/schemo/internal/domain'
import Icon from '../ui/Icon.vue'
import RoleMenu from './RoleMenu.vue'
import { parseEmails } from '../../lib/people'
import { useToast } from '../../composables/useToast'
import { t } from '../../i18n'
import { isCommitEnter } from '../../lib/keys'

// The last row of a team list, kept in view while the list scrolls, where people are invited by
// address. Enter, a comma or a pasted list takes every address in it at once; what does not read as
// an address stays in the field to be fixed.
const { roles, known, disabled = false } = defineProps<{
  roles: Role[]
  known: string[]
  disabled?: boolean
}>()

const emit = defineEmits<{ (e: 'invite', emails: string[], roleId: string, already: number): void }>()

const roleId = defineModel<string>('roleId', { required: true })

const draft = ref('')
const toast = useToast()

const roleName = computed(
  () => roles.find((role) => role.id === roleId.value)?.name ?? t('workspaces.roleDefault')
)

function take(text: string) {
  const { ok, bad } = parseEmails(text)
  const listed = new Set(known.map((email) => email.toLowerCase()))
  const fresh = ok.filter((email) => !listed.has(email))
  if (fresh.length) emit('invite', fresh, roleId.value, ok.length - fresh.length)
  else if (ok.length) toast.show(ok.length > 1 ? t('workspaces.allListed') : t('workspaces.listed', { email: ok[0] }), 'plain')
  if (bad.length) toast.show(t('workspaces.badEmail'), 'error')
  draft.value = bad.join(', ')
}

function onKeydown(event: KeyboardEvent) {
  if ((isCommitEnter(event) || event.key === ',') && draft.value.trim()) {
    event.preventDefault()
    take(draft.value)
  }
}

// A single pasted address is left to be finished by hand; a pasted list is taken at once.
function onPaste(event: ClipboardEvent) {
  const pasted = event.clipboardData?.getData('text') ?? ''
  if (!/[\s,;]/.test(pasted.trim())) return
  event.preventDefault()
  take(`${draft.value} ${pasted}`)
}
</script>

<template>
  <div class="invite-line">
    <span class="plus"><Icon name="Plus" :size="14" /></span>
    <input
      v-model="draft"
      class="invite-input"
      spellcheck="false"
      autocorrect="off"
      autocapitalize="off"
      :disabled
      :placeholder="t('workspaces.invitePlaceholder')"
      :aria-label="t('workspaces.invitePlaceholder')"
      @keydown="onKeydown"
      @paste="onPaste"
    />
    <RoleMenu :roles :role-id="roleId" :role-name="roleName" :disabled @pick="roleId = $event" />
  </div>
</template>

<style scoped>
@reference "../../style.css";

.invite-line {
  @apply sticky bottom-0 flex items-center gap-3;
  z-index: 1;
  height: 3.25rem;
  padding: 0 0.625rem 0 0.75rem;
  background: var(--bg);
  box-shadow: inset 0 1px 0 var(--line2);
}

.invite-line:first-child {
  box-shadow: none;
}

.plus {
  @apply flex-none flex items-center justify-center rounded-full text-text-tertiary;
  width: 1.75rem;
  height: 1.75rem;
  background: var(--chip);
}

.invite-input {
  @apply flex-1 min-w-0 h-8 p-0 border-0 bg-transparent text-13 text-text outline-none;
  font-family: inherit;
}
</style>
