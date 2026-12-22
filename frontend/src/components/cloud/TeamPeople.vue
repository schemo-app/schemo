<script setup lang="ts">
import { computed, ref, useTemplateRef, watch } from 'vue'
import Confirm from '../ui/Confirm.vue'
import DropdownMenuItem from '../ui/DropdownMenuItem.vue'
import SearchField from '../ui/SearchField.vue'
import InviteLine from './InviteLine.vue'
import PeopleList from './PeopleList.vue'
import PersonRow from './PersonRow.vue'
import RoleMenu from './RoleMenu.vue'
import { useToast } from '../../composables/useToast'
import { formatAgo, t } from '../../i18n'
import type { useWorkspaceTeam } from '../../composables/useWorkspaceTeam'

// Everybody in a team's workspace and everybody invited to it, searchable, with the line to invite
// more at the foot of the list. The team is the pane's (useWorkspaceTeam.ts).
const props = defineProps<{ state: ReturnType<typeof useWorkspaceTeam> }>()

const { team, asking, failure, canManage, canInvite, invite, give, drop, revoke } = props.state

const toast = useToast()
const query = ref('')
const list = useTemplateRef<InstanceType<typeof PeopleList>>('list')

const roles = computed(() => team.value?.roles ?? [])

// A new invitation starts as an editor, the role most people are invited for, when the organisation has it.
const inviteRole = ref('')
watch(roles, (list) => {
  if (!list.some((role) => role.id === inviteRole.value)) {
    inviteRole.value = (list.find((role) => role.name === 'Editor') ?? list[0])?.id ?? ''
  }
}, { immediate: true })

const needle = computed(() => query.value.trim().toLowerCase())
const matches = (...texts: (string | undefined)[]) =>
  !needle.value || texts.join(' ').toLowerCase().includes(needle.value)

const members = computed(() => (team.value?.members ?? []).filter((one) => matches(one.email, one.name)))
const invites = computed(() => (team.value?.invites ?? []).filter((one) => matches(one.email)))
const known = computed(() => [
  ...(team.value?.members ?? []).map((one) => one.email),
  ...(team.value?.invites ?? []).flatMap((one) => (one.email ? [one.email] : [])),
])

const loading = computed(() => asking.value && !team.value)
const nobody = computed(() => !!team.value && !!needle.value && !members.value.length && !invites.value.length)

const leaving = ref<{ userId: string; name: string } | null>(null)

function removeLeaving() {
  const one = leaving.value
  leaving.value = null
  if (one) void drop(one.userId)
}

async function send(emails: string[], roleId: string, already: number) {
  const sent = await invite(emails, roleId)
  if (sent) {
    const note = t('workspaces.invitesSent', sent)
    toast.show(already ? `${note} · ${t('workspaces.alreadyCount', already)}` : note)
  }
  await list.value?.scrollToEnd()
}
</script>

<template>
  <div class="people">
    <SearchField v-model="query" look="panel" :label="t('workspaces.peopleSearch')" />

    <PeopleList ref="list">
      <div v-if="loading" :title="t('workspaces.membersLoading')">
        <div v-for="width in [30, 42, 36, 28]" :key="width" class="skeleton">
          <span class="sk sk-avatar"></span>
          <span class="sk-lines">
            <span class="sk sk-name" :style="{ width: `${width}%` }"></span>
            <span class="sk sk-mail"></span>
          </span>
          <span class="sk sk-role"></span>
        </div>
      </div>

      <PersonRow
        v-for="one in members"
        :key="one.userId"
        :label="one.name || one.email"
        :email="one.email"
        :sub="one.name ? one.email : ''"
        :you="one.self ? t('workspaces.you') : ''"
      >
        <!-- The owner's place and one's own are not handed out from here. -->
        <RoleMenu
          v-if="canManage && !one.self && one.roleName !== 'Owner'"
          :roles
          :role-id="one.roleId"
          :role-name="one.roleName"
          :disabled="asking"
          @pick="give(one.userId, $event)"
        >
          <template #actions>
            <DropdownMenuItem class="danger" @select="leaving = { userId: one.userId, name: one.name || one.email }">{{ t('workspaces.removeMember') }}</DropdownMenuItem>
          </template>
        </RoleMenu>
        <RoleMenu v-else :role-id="one.roleId" :role-name="one.roleName" />
      </PersonRow>

      <template v-if="invites.length">
        <div class="people-section">{{ t('workspaces.invitesTitle', { n: invites.length }) }}</div>
        <!-- An invitation to nobody in particular is a link, and says so instead of drawing an empty row. -->
        <PersonRow
          v-for="one in invites"
          :key="one.id"
          quiet
          :label="one.email || t('workspaces.inviteWaiting')"
          :email="one.email ?? ''"
          :sub="one.createdAt ? t('workspaces.inviteSince', { ago: formatAgo(one.createdAt) }) : ''"
        >
          <RoleMenu :role-id="one.roleId" :role-name="one.roleName ?? ''" :disabled="asking">
            <template v-if="canManage" #actions>
              <DropdownMenuItem class="danger" @select="revoke(one.id)">{{ t('workspaces.revokeInvite') }}</DropdownMenuItem>
            </template>
          </RoleMenu>
        </PersonRow>
      </template>

      <div v-if="nobody" class="nobody">{{ t('workspaces.nobodyFound') }}</div>

      <InviteLine
        v-if="canInvite && team"
        v-model:role-id="inviteRole"
        :roles
        :known
        :disabled="asking"
        @invite="send"
      />
    </PeopleList>

    <p v-if="failure" class="note">{{ failure }}</p>

    <Confirm
      v-if="leaving"
      :title="t('workspaces.removeMemberTitle', { name: leaving.name })"
      :description="t('workspaces.removeMemberText')"
      :action="t('workspaces.removeMember')"
      @close="leaving = null"
      @confirm="removeLeaving"
    />
  </div>
</template>

<style scoped>
@reference "../../style.css";

.people {
  @apply flex-1 min-h-0 flex flex-col gap-3;
  padding: 16px 24px 20px;
}

.nobody {
  @apply text-center text-13 text-text-tertiary;
  padding: 1.75rem 1rem;
}

.skeleton {
  @apply flex items-center gap-3;
  height: 3.25rem;
  padding: 0 0.75rem;
}

.skeleton + .skeleton {
  box-shadow: inset 0 1px 0 var(--line2);
}

.sk-avatar {
  @apply rounded-full;
  width: 1.75rem;
  height: 1.75rem;
}

.sk-lines {
  @apply flex-1 flex flex-col gap-1.5;
}

.sk-name {
  height: 0.625rem;
  border-radius: 0.3125rem;
}

.sk-mail {
  width: 24%;
  height: 0.5rem;
  border-radius: 0.25rem;
}

.sk-role {
  width: 5.625rem;
  height: 1.5rem;
  border-radius: 0.4375rem;
}

.note {
  @apply m-0 text-12;
  color: var(--red-text);
}
</style>
