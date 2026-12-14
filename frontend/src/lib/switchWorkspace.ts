import { useCollectionsStore } from '../stores/collections'
import { useEnvironmentsStore } from '../stores/environments'
import { useRecordsStore } from '../stores/records'
import { useTabsStore } from '../stores/tabs'
import { useWorkspacesStore } from '../stores/workspaces'
import { useCookiesStore } from '../stores/cookies'
import { usePublicationsStore } from '../stores/publications'
import { flushAll, reloadScripts } from '../stores/content'

/** Opens another workspace once unsaved work is settled. The window follows the open workspace by
 *  itself, whoever changed it (useAppEvents). */
export async function switchWorkspace(id: string): Promise<void> {
  const workspaces = useWorkspacesStore()
  if (id === workspaces.activeId) return
  if (!(await useCollectionsStore().askUnsaved())) return
  // Every tab's owed keystrokes go home before the workspace changes: the drafts are the workspace's.
  await flushAll()
  await workspaces.switch(id).catch(() => {})
}

/** Forgets what the window holds of a workspace and reads the open one. */
export async function enterWorkspace(): Promise<void> {
  const records = useRecordsStore()
  const collections = useCollectionsStore()
  const tabs = useTabsStore()
  const environments = useEnvironmentsStore()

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
