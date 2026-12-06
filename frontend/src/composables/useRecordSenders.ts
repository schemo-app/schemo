import { computed } from 'vue'
import type { Record as RequestRecord } from '../../bindings/schemo/internal/domain'
import { t } from '../i18n'
import { useWorkspacesStore } from '../stores/workspaces'
import { useWorkspaceTeam } from './useWorkspaceTeam'

/** Who sent each record, in a team workspace: the history names the sender only there. */
export function useRecordSenders() {
  const workspaces = useWorkspacesStore()
  const workspace = computed(() => workspaces.active)
  const kind = computed(() => workspace.value?.kind ?? '')
  const { team } = useWorkspaceTeam(workspace, kind)

  const shown = computed(() => kind.value === 'team')
  // A team answer for another workspace is the one before the switch, and names nobody here.
  const members = computed(() => {
    const list = team.value?.workspaceId === workspace.value?.id ? team.value?.members ?? [] : []
    return new Map(list.map((member) => [member.userId, member]))
  })

  function senderName(record: RequestRecord): string {
    const member = members.value.get(record.senderId ?? '')
    return member?.name?.trim() || member?.email || t('history.unknownSender')
  }

  return { shown, senderName }
}
