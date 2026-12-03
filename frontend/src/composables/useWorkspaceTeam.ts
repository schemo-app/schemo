import { computed, ref, watch, type Ref } from 'vue'
import { Members, type Team } from '../../bindings/schemo/internal/cloud'
import type { Workspace } from '../../bindings/schemo/internal/domain'
import { useAccount } from './useAccount'
import { describeFailure, t } from '../i18n'

/** The shown workspace's team, read from the cloud (nothing is kept locally) and again after every change. */
export function useWorkspaceTeam(workspace: Ref<Workspace | null>, kind: Ref<string>) {

  const team = ref<Team | null>(null)
  const asking = ref(false)
  const failure = ref('')

  // Signed out, the cloud is not asked: it would only refuse.
  const { state } = useAccount()
  const signedOut = computed(() => state.value !== null && state.value.signedIn !== true)
  const linked = computed(
    () => kind.value === 'team' && !!workspace.value?.remoteId && !signedOut.value
  )
  const canManage = computed(() => workspace.value?.access?.manageMembers ?? false)
  const canInvite = computed(() => workspace.value?.access?.invite ?? false)

  // Only the latest question is drawn: an answer that arrives after the workspace on screen changed, or
  // after a newer question, is the team of somewhere else.
  let latestAsk = 0

  // Every change answers with the whole team, so the block is drawn from what the server just said.
  async function ask(call?: (workspaceId: string) => Promise<Team>) {
    const ticket = ++latestAsk
    const target = workspace.value
    if (!target || !linked.value) {
      team.value = null
      failure.value = ''
      asking.value = false
      return
    }
    asking.value = true
    failure.value = ''
    try {
      const answer = await (call ?? Members.Team)(target.id)
      if (ticket === latestAsk) team.value = answer
    } catch (error) {
      if (ticket === latestAsk) failure.value = describeFailure(error)
      if (call && ticket === latestAsk) {
        // The write may have committed before refreshing the team failed.
        try {
          const answer = await Members.Team(target.id)
          if (ticket === latestAsk) team.value = answer
        } catch {
          // Keep the original failure until the server can answer again.
        }
      }
    } finally {
      if (ticket === latestAsk) asking.value = false
    }
  }

  // A string key, not an array: a new array per run would fire on every reload and ask again.
  watch(
    () => [workspace.value?.id, workspace.value?.remoteId, kind.value, linked.value].join('|'),
    () => {
      // The team on screen is another workspace's until this one answers: a skeleton stands in.
      team.value = null
      void ask()
    },
    { immediate: true }
  )

  // Each address is its own invitation, so one refused address does not hold back the rest; the
  // refusals are said together once the team has been read again. Returns how many went out.
  async function invite(emails: string[], roleId: string): Promise<number> {
    const refused: string[] = []
    await ask(async (id) => {
      let held: Team | null = null
      for (const email of emails) {
        try {
          held = await Members.Invite(id, email, roleId)
        } catch (error) {
          refused.push(t('workspaces.inviteRefused', { email, reason: describeFailure(error) }))
        }
      }
      return held ?? Members.Team(id)
    })
    if (refused.length) failure.value = refused.join('; ')
    return emails.length - refused.length
  }

  const give = (userId: string, roleId: string) =>
    roleId ? ask((id) => Members.SetRole(id, userId, roleId)) : Promise.resolve()
  const drop = (userId: string) => ask((id) => Members.Remove(id, userId))
  const revoke = (inviteId: string) => ask((id) => Members.Revoke(id, inviteId))

  return {
    team, asking, failure, signedOut, canManage, canInvite,
    invite, give, drop, revoke,
  }
}
