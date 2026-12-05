<script setup lang="ts">
import { useColorLabels } from '../../composables/useColorLabels'
import { computed, onMounted, ref, useTemplateRef, watch } from 'vue'
import { Members } from '../../../bindings/schemo/internal/cloud'
import { Feature, type Role } from '../../../bindings/schemo/internal/domain'
import type { InviteOutcome } from '../../../bindings/schemo/internal/workspace'
import Button from '../ui/Button.vue'
import ColorSwatches from '../ui/ColorSwatches.vue'
import Segment from '../ui/Segment.vue'
import ManagerHeader from '../ui/ManagerHeader.vue'
import DropdownMenuItem from '../ui/DropdownMenuItem.vue'
import InviteLine from '../cloud/InviteLine.vue'
import PeopleList from '../cloud/PeopleList.vue'
import PersonRow from '../cloud/PersonRow.vue'
import RoleMenu from '../cloud/RoleMenu.vue'
import SignInGate from '../cloud/SignInGate.vue'
import { WORKSPACE_COLORS, WORKSPACE_TINTS } from '../../lib/workspacePalette'
import { useWorkspacesStore } from '../../stores/workspaces'
import { useSheetNotice } from '../../composables/useSheetNotice'
import { usePlan } from '../../composables/usePlan'
import { useAccount } from '../../composables/useAccount'
import { describeFailure, t } from '../../i18n'
import { isComposing } from '../../lib/keys'

// A team workspace is created in the account at once so its invitations can go out with it, which
// needs a sign-in and a plan that carries the feature.
const emit = defineEmits<{ (e: 'cancel'): void; (e: 'close'): void }>()

const workspaces = useWorkspacesStore()
const { notice, setNotice } = useSheetNotice()
const { includes } = usePlan()

// Invitations written while the workspace is being made: they go out the moment the account has it.
const drafts = ref<{ email: string; roleId: string }[]>([])
const list = useTemplateRef<InstanceType<typeof PeopleList>>('list')

// The roles that may be handed out here, read the moment the form opens on a team workspace: the workspace
// they are for does not exist yet, so they are the organisation's own — see `Members.Roles`.
const roles = ref<Role[]>([])
const rolesFailed = ref('')

// Signed out is known only once the account has answered: until then the form does not close a door
// it may not need to, and the answer is asked for here in case nothing in the window has yet.
const { state, loadAccount } = useAccount()
const signedOut = computed(() => state.value !== null && state.value.signedIn !== true)

const mayShare = computed(() => includes(Feature.FeatureSharedSpaces))

// The person making the workspace is its owner, drawn first so the invitations read as joining them.
const me = computed(() => (state.value?.signedIn ? state.value.account : null))

const inviteRole = ref('')
const known = computed(() => [me.value?.email ?? '', ...drafts.value.map((one) => one.email)])
const roleOf = (id: string) => roles.value.find((role) => role.id === id)?.name ?? t('workspaces.roleDefault')

const colorLabels = useColorLabels('workspaces', WORKSPACE_COLORS)

// Without the feature the choice is disabled with the reason; signed out, the tab explains itself.
const kinds = computed(() => [
  { value: 'personal', label: t('workspaces.kindPersonal') },
  { value: 'team', label: t('workspaces.kindTeam'), soon: !mayShare.value },
])

const name = ref('')
const color = ref<string>(WORKSPACE_COLORS[0])
const kind = ref<string>('personal')

// A team's workspace chosen without an account: there is nowhere to make it and nobody to invite, so
// the tab says so instead of the invitations.
const needsAccount = computed(() => kind.value === 'team' && signedOut.value)

// A workspace that cannot be made is not offered to be made: the button is off whenever the server
// would refuse the team's workspace — no account, or a plan that does not carry it.
const mayCreate = computed(() => kind.value !== 'team' || (mayShare.value && !signedOut.value))

// The block is drawn for a team's workspace and for nothing else: nobody is invited into a workspace of
// somebody's own, and the server refuses it — the form does not offer what would be refused.
const asking = computed(() => kind.value === 'team' && mayShare.value && !signedOut.value)

// The roles are read when the block is first drawn rather than when the form opens: a person who is
// making a workspace of their own never needs them, and that is most people.
watch(asking, (wanted) => {
  if (wanted) void loadRoles()
})

onMounted(() => {
  if (state.value === null) void loadAccount()
  if (asking.value) void loadRoles()
})

async function loadRoles() {
  if (roles.value.length > 0) return
  rolesFailed.value = ''
  try {
    roles.value = (await Members.Roles()) ?? []
    // A new invitation starts as an editor, the role most people are invited for, when the organisation has it.
    inviteRole.value = (roles.value.find((role) => role.name === 'Editor') ?? roles.value[0])?.id ?? ''
  } catch (error) {
    rolesFailed.value = describeFailure(error)
  }
}

async function create() {
  // Enter in the name field comes here too, past the button that is off.
  if (!mayCreate.value) return
  const invites = drafts.value

  let made: { id: string; invites: InviteOutcome[] }
  try {
    made = await workspaces.create({ name: name.value, color: color.value, kind: kind.value, invites })
  } catch (error) {
    setNotice(describeFailure(error))
    return
  }

  // The workspace exists once the account has it; a refused invitation does not undo it.
  const refused = made.invites.filter((one) => one.failure)
  if (refused.length > 0) {
    setNotice(
      refused
        .map((one) => t('workspaces.inviteRefused', {
          email: one.email,
          reason: describeFailure({ cause: one.failure }),
        }))
        .join('; '),
    )
  }
}

function addDrafts(emails: string[], roleId: string) {
  drafts.value = [...drafts.value, ...emails.map((email) => ({ email, roleId }))]
  void list.value?.scrollToEnd()
}

function dropDraft(email: string) {
  drafts.value = drafts.value.filter((one) => one.email !== email)
}

function cancel() {
  emit('cancel')
}
</script>

<template>
  <div class="pane">
    <ManagerHeader :title="t('workspaces.newTitle')" @close="emit('close')" />
    <div class="pane-body">
      <div class="pair">
        <label class="field">
          <span class="field-label">{{ t('workspaces.nameLabel') }}</span>
          <input
            v-model="name"
            class="input"
            maxlength="40"
            spellcheck="false"
            autocorrect="off"
            autocapitalize="off"
            :placeholder="t('workspaces.namePlaceholder')"
            @keydown.enter="!isComposing($event) && create()"
          />
        </label>

        <div class="field tight">
          <span class="field-label">{{ t('workspaces.colorLabel') }}</span>
          <ColorSwatches
            :value="color"
            :colors="WORKSPACE_COLORS"
            :tints="WORKSPACE_TINTS"
            :labels="colorLabels"
            @pick="color = $event"
          />
        </div>
      </div>

      <div class="field">
        <span class="field-label">{{ t('workspaces.kindLabel') }}</span>
        <Segment
          class="kinds"
          :options="kinds"
          :value="kind"
          :soon-hint="t('workspaces.notInPlan')"
          @pick="kind = $event"
        />
      </div>

      <!-- What "Team" needs, said where its invitations would stand, and the way in under it. Once
           signed in, the invitations take its place. -->
      <SignInGate v-if="needsAccount" :note="t('workspaces.teamNeedsAccount')" />

      <!-- Who is invited while the workspace is being made: the same list the workspace's people screen
      draws, with the owner first and each address beside the role it will hold. -->
      <div v-if="asking" class="field">
        <span class="field-label">{{ t('workspaces.membersTeam') }}</span>

        <PeopleList ref="list">
          <PersonRow
            v-if="me"
            :label="me.name || me.email"
            :email="me.email"
            :sub="me.name ? me.email : ''"
            :you="t('workspaces.you')"
          >
            <RoleMenu role-id="" role-name="Owner" />
          </PersonRow>

          <template v-if="drafts.length">
            <div class="people-section">{{ t('workspaces.invitesTitle', { n: drafts.length }) }}</div>
            <PersonRow
              v-for="one in drafts"
              :key="one.email"
              quiet
              :label="one.email"
              :email="one.email"
              :sub="t('workspaces.inviteAfterCreate')"
            >
              <RoleMenu :roles :role-id="one.roleId" :role-name="roleOf(one.roleId)" @pick="one.roleId = $event">
                <template #actions>
                  <DropdownMenuItem class="danger" @select="dropDraft(one.email)">{{ t('workspaces.dropDraft') }}</DropdownMenuItem>
                </template>
              </RoleMenu>
            </PersonRow>
          </template>

          <InviteLine v-model:role-id="inviteRole" :roles :known @invite="addDrafts" />
        </PeopleList>

        <p v-if="rolesFailed" class="roles-failed">{{ rolesFailed }}</p>
      </div>
    </div>

    <div class="foot">
      <span class="notice" :class="{ bad: !!notice }">{{ notice }}</span>
      <Button size="field" @click="cancel">{{ t('common.cancel') }}</Button>
      <Button size="field" variant="primary" :disabled="!mayCreate" @click="create">
        {{ t('workspaces.createAction') }}
      </Button>
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.pane {
  @apply flex-1 min-w-0 flex flex-col min-h-0;
}

.pane-body {
  @apply flex-1 min-h-0 overflow-y-auto flex flex-col gap-4.5;
  padding: 12px 24px 24px;
}

.pair {
  @apply flex gap-3.5 items-end;
}

.field {
  @apply flex flex-col gap-1.5 min-w-0;
}

.pair > .field {
  @apply flex-1;
}

.pair > .field.tight {
  @apply flex-none;
}

.field-label {
  @apply section-label;
}

.input {
  @apply w-full h-8 px-2.5 rounded-lg text-13 text-text outline-none;
  font-family: inherit;
  background: var(--bg-panel);
  border: 1px solid var(--accent);
  box-shadow: 0 0 0 3px var(--accent-soft);
}

.kinds {
  max-width: 16.25rem;
}

.roles-failed {
  @apply m-0 text-12;
  color: var(--red-text);
}

.foot {
  @apply flex-none flex items-center gap-2.5;
  min-height: 44px;
  padding: 6px 24px;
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
