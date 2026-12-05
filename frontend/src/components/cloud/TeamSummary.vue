<script setup lang="ts">
import { computed } from 'vue'
import Icon from '../ui/Icon.vue'
import SignInGate from './SignInGate.vue'
import { avatarColor, initialOf } from '../../lib/people'
import { roleLabel } from '../../lib/roles'
import { t } from '../../i18n'
import type { useWorkspaceTeam } from '../../composables/useWorkspaceTeam'

// The team in one line on the workspace's own page: a few faces, how many people, and the way into
// the full list where they are managed.
const props = defineProps<{ state: ReturnType<typeof useWorkspaceTeam> }>()

defineEmits<{ (e: 'open'): void }>()

const { team, asking, failure, signedOut, canManage, canInvite } = props.state

const members = computed(() => team.value?.members ?? [])
const faces = computed(() => members.value.slice(0, 5))

const second = computed(() => {
  const waiting = team.value?.invites?.length ?? 0
  if (canManage.value && waiting) return t('workspaces.invitesWaiting', waiting)
  const self = members.value.find((one) => one.self)
  return self ? t('workspaces.yourRole', { role: roleLabel(self.roleName).toLowerCase() }) : ''
})
</script>

<template>
  <SignInGate v-if="signedOut" :note="t('workspaces.membersNeedAccount')" />

  <!-- Until the account answers, the card's shape stands in, so "nobody" is never said for "not yet". -->
  <div v-else-if="asking && !team" class="summary" :title="t('workspaces.membersLoading')">
    <span class="sk sk-faces"></span>
    <span class="lines">
      <span class="sk sk-line"></span>
      <span class="sk sk-line thin"></span>
    </span>
  </div>

  <button v-else-if="team" type="button" class="summary open" @click="$emit('open')">
    <span class="faces">
      <span
        v-for="one in faces"
        :key="one.userId"
        class="face"
        :style="{ background: avatarColor(one.email) }"
      >{{ initialOf(one.name || one.email) }}</span>
    </span>
    <span class="lines">
      <span class="count">{{ t('counts.members', members.length) }}</span>
      <span v-if="second" class="second">{{ second }}</span>
    </span>
    <span class="go">
      {{ t(canManage || canInvite ? 'workspaces.manage' : 'workspaces.look') }}
      <Icon name="ChevronRight" :size="12" class="go-caret" />
    </span>
  </button>

  <p v-else-if="failure" class="note">{{ failure }}</p>
</template>

<style scoped>
@reference "../../style.css";

.summary {
  @apply flex items-center gap-3.5 rounded-xl text-start text-13 text-text;
  height: 3.75rem;
  padding: 0 0.875rem;
  box-shadow: inset 0 0 0 1px var(--border);
}

.summary.open {
  @apply w-full border-0 bg-transparent cursor-pointer;
  padding-inline-end: 0.625rem;
  font: inherit;
}

.summary.open:hover {
  @apply bg-bg-hover;
}

.faces {
  @apply flex flex-none;
}

.face {
  @apply flex items-center justify-center rounded-full text-white font-semibold;
  width: 1.625rem;
  height: 1.625rem;
  font-size: var(--text-11);
  box-shadow: 0 0 0 2px var(--bg);
}

.face + .face {
  margin-inline-start: -0.375rem;
}

.lines {
  @apply flex-1 min-w-0 flex flex-col gap-0.5;
}

.count {
  @apply font-medium;
}

.second {
  @apply text-12 text-text-tertiary;
}

.go {
  @apply flex-none flex items-center gap-1.5 h-8 rounded-lg;
  padding: 0 0.625rem 0 0.75rem;
  box-shadow: inset 0 0 0 1px var(--border);
}

.go-caret {
  @apply text-text-tertiary;
}

.sk-faces {
  width: 6.5rem;
  height: 1.625rem;
  border-radius: 0.8125rem;
}

.lines .sk-line {
  width: 7.5rem;
  height: 0.625rem;
  border-radius: 0.3125rem;
}

.lines .sk-line.thin {
  width: 11.25rem;
  height: 0.5rem;
  border-radius: 0.25rem;
}

.note {
  @apply m-0 text-13;
  color: var(--red-text);
}
</style>
