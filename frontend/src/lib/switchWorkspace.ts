import { useCollectionsStore } from '../stores/collections'
import { useEnvironmentsStore } from '../stores/environments'
import { useRecordsStore } from '../stores/records'
import { useTabsStore } from '../stores/tabs'
import { useWorkspacesStore } from '../stores/workspaces'
import { useCookiesStore } from '../stores/cookies'
import { usePublicationsStore } from '../stores/publications'
import { flushAll, reloadScripts } from '../stores/content'
import { useToast } from '../composables/useToast'
import { callOrToast } from './calls'

/** Opens another workspace; unsaved edits stay in the one being left. The window follows the open
 *  workspace by itself, whoever changed it (useAppEvents). */
export async function switchWorkspace(id: string): Promise<void> {
  const workspaces = useWorkspacesStore()
  if (id === workspaces.activeId) return
  await flushAll()
  await callOrToast(workspaces.switch(id), 'workspaces.switchFailed')
}

/** Forgets what the window holds of a workspace and reads the open one. */
export async function enterWorkspace(): Promise<void> {
  const records = useRecordsStore()
  const collections = useCollectionsStore()
  const tabs = useTabsStore()
  const environments = useEnvironmentsStore()

  // An offer still on screen would put its thing back into the workspace being entered.
  useToast().withdraw()
  records.reset()
  collections.reset()
  tabs.reset()
  environments.reset()
  // The pages are read when the tree arrives.
  usePublicationsStore().reset()

  await Promise.all([
    useCookiesStore().reset(),
    tabs.load().then(reloadScripts),
    records.load(),
    collections.load(),
    environments.load().then(environments.ensureDefaults),
  ])
}
