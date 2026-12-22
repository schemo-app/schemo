import { computed, onMounted } from 'vue'
import { t } from '../i18n'
import { useWorkspacesStore } from '../stores/workspaces'

/**
 * Who else loses the history deleted here. A synced workspace deletes on the server too, unless the
 * person may only read it; a local one concerns this device alone and has nothing to say.
 */
export function useHistoryReach() {
  const workspaces = useWorkspacesStore()

  // The settings window opens without the workspaces.
  onMounted(async () => {
    if (workspaces.state === null) await workspaces.load().catch(() => {})
  })

  const known = computed(() => workspaces.state !== null)
  const reach = computed(() => {
    const workspace = workspaces.active
    if (!workspace?.remoteId || !workspace.access.write) return ''
    return t(workspace.kind === 'team' ? 'history.clearsTeam' : 'history.clearsDevices')
  })

  return { known, reach }
}
