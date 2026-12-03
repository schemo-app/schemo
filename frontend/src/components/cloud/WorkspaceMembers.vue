<script setup lang="ts">
import Select from '../ui/Select.vue'
import InviteFoot from './InviteFoot.vue'
import InviteRow from './InviteRow.vue'
import MemberRow from './MemberRow.vue'
import SignInGate from './SignInGate.vue'
import { formatAgo, t } from '../../i18n'
import type { useWorkspaceTeam } from '../../composables/useWorkspaceTeam'

// Who is in a team's workspace and who is invited to it, with the rows written to invite more; a workspace
// of somebody's own is drawn without the block. The team itself is the pane's (useWorkspaceTeam.ts).
const props = defineProps<{
  state: ReturnType<typeof useWorkspaceTeam>
}>()

const {
  team, asking, failure, signedOut, drafts, canManage, canInvite,
  addDraft, dropDraft, send, give, drop, revoke, roleName,
} = props.state
</script>

<template>
  <!-- A team's people are the cloud's to say, and without a sign-in it is not asked: the frame says
  so, with the way in under it, instead of an empty list and the cloud's refusal. The create form
  draws the same frame for the same reason. -->
  <SignInGate v-if="signedOut" :note="t('workspaces.membersNeedAccount')" />

  <template v-else>
    <!-- An empty frame is not drawn. A workspace that has just been linked is one the account has not
    answered about yet, and a card with nothing in it says "nobody" where the truth is "not yet"; the
    line under it says which of the two it is. -->
    <div v-if="asking && !team" class="card" :title="t('workspaces.membersLoading')">
      <div v-for="width in [46, 34]" :key="width" class="member-skeleton">
        <span class="sk" :style="{ width: `${width}%` }"></span>
        <span class="sk member-skeleton-role"></span>
      </div>
    </div>
    <div v-else-if="team?.members?.length || team?.invites?.length || drafts.length" class="card">
      <MemberRow
        v-for="one in team?.members ?? []"
        :key="one.userId"
        :drop-icon="!one.self && canManage ? 'X' : undefined"
        :drop-title="t('workspaces.removeMember')"
        :disabled="asking"
        @drop="drop(one.userId)"
      >
        <span class="member-name" data-fit-title>
          {{ one.name || one.email }}<span v-if="one.self" class="member-you"> · {{
            t('workspaces.you') }}</span>
        </span>
        <template #role>
          <Select
            v-if="one.self || !canManage || !team?.roles?.length"
            :model-value="one.roleId"
            :options="[{ value: one.roleId, label: roleName(one.roleName) }]"
            disabled
          />
          <Select
            v-else
            :options="(team?.roles ?? []).map((role) => ({ value: role.id, label: roleName(role.name) }))"
            :model-value="one.roleId"
            :disabled="asking"
            @update:model-value="give(one.userId, $event)"
          />
        </template>
      </MemberRow>

      <!-- Invitations nobody has taken up yet, and how long each has been standing there. The address
      is what the letter went to, and an invitation to nobody in particular says that instead of drawing
      an empty row. -->
      <MemberRow
        v-for="one in team?.invites ?? []"
        :key="one.id"
        quiet
        drop-icon="X"
        :drop-title="t('workspaces.revokeInvite')"
        :disabled="asking"
        @drop="revoke(one.id)"
      >
        <span class="member-column">
          <span class="member-name muted" data-fit-title>{{ one.email || t('workspaces.inviteWaiting') }}</span>
          <span v-if="one.createdAt" class="member-since">
            {{ t('workspaces.inviteSince', { ago: formatAgo(one.createdAt) }) }}
          </span>
        </span>
        <template #role>
          <Select
            :model-value="one.roleId"
            :options="[{ value: one.roleId, label: roleName(one.roleName ?? '') }]"
            disabled
          />
        </template>
      </MemberRow>

      <InviteRow
        v-for="row in drafts"
        :key="row.key"
        v-model:email="row.email"
        v-model:role-id="row.roleId"
        :roles="team?.roles ?? []"
        @enter="send(row)"
        @drop="dropDraft(row.key)"
      />
    </div>

    <InviteFoot
      :can-invite="canInvite"
      :failure
      :busy="asking"
      :has-invitations="drafts.length > 0 || Boolean(team?.invites?.length)"
      @add="addDraft"
    />
  </template>
</template>

<style scoped>
@reference "../../style.css";

.card {
  @apply flex flex-col gap-px rounded-[0.625rem] border border-border p-1;
}

.member-name {
  @apply flex-1 min-w-0 text-12 fade-end;
}

.member-name.muted {
  @apply text-text-tertiary;
}

.member-you {
  @apply text-text-tertiary;
}

.member-column {
  @apply flex flex-col flex-1 min-w-0;
}

.member-since {
  @apply text-10 text-text-tertiary;
}

.member-skeleton {
  @apply flex items-center justify-between;
  height: 2.5rem;
  padding: 0 0.75rem;
  gap: 0.625rem;
}

.member-skeleton + .member-skeleton {
  border-top: 1px solid var(--line2);
}

.member-skeleton .sk {
  height: 0.625rem;
  border-radius: 0.3125rem;
}

.member-skeleton .member-skeleton-role {
  width: 4rem;
  height: 0.5rem;
  border-radius: 0.25rem;
}

</style>
