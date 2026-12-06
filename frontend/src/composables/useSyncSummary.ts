import { computed, ref } from 'vue'
import { Code } from '../../bindings/schemo/internal/domain'
import { formatAgo, formatIn, t } from '../i18n'
import { syncingOff, useSyncStore } from '../stores/sync'
import { useWorkspacesStore } from '../stores/workspaces'
import { metaLine } from '../lib/format'

/**
 * The sync row of the account pane: one tone, title and note for where syncing stands — off,
 * running, refused, stuck on a conflict or all caught up — and the one action that fits it.
 */
export function useSyncSummary() {
  const sync = useSyncStore()
  const workspaces = useWorkspacesStore()

  const off = computed(() => syncingOff(sync.workspaces))
  const linkedWorkspaces = computed(() => sync.workspaces.filter((workspace) => workspace.remoteId !== ''))
  const waiting = computed(() => sync.waitingCount)

  // Each reason a round comes to nothing, said as the thing it is about: "the server is not
  // answering" about a workspace that is gone sends a person to wait on a server that is answering fine.
  function failureWord(code: Code): string {
    switch (code) {
      case Code.CodeServerUnreachable:
        return t('sync.noServer')
      case Code.CodeWorkspaceMissing:
      case Code.CodeNotFound:
        return t('sync.gone')
      case Code.CodeNotAllowed:
        return t('sync.notAllowed')
      default:
        return t('sync.refused')
    }
  }

  // A round somebody asked for is the button's own business. The engine also tells when a round of
  // its own is on, and the row draws both the same way.
  const runningNow = ref(false)

  async function syncNow(): Promise<void> {
    if (runningNow.value) return
    runningNow.value = true
    try {
      await sync.runRound()
    } catch {
      // The round that fell over recorded its failure, and the answer carrying it may be the one that
      // was lost: the pane reads the status again rather than keeping a picture of what just failed.
      await sync.load()
    } finally {
      runningNow.value = false
    }
  }

  const conflict = computed(() => sync.status?.conflict ?? null)

  // The workspace the conflict stands in, named as the rail names it; a workspace gone from the list falls
  // back to the row the edit was about.
  const conflictName = computed(() => {
    const held = conflict.value
    if (!held) return ''
    const workspace = sync.workspaces.find((one) => one.id === held.workspaceId)
    return workspace?.name || held.name
  })

  // Counts are of the round in flight, then of the last exchange.
  const syncRow = computed(() => {
    if (off.value) {
      return { tone: 'quiet', title: t('sync.offTitle'), note: t('sync.offNote'), action: '', act: doNothing }
    }
    if ((sync.status?.round ?? false) || runningNow.value) {
      return { tone: 'run', title: t('sync.nowRunning'), note: exchanging(), action: '', act: doNothing }
    }
    if (sync.status?.failure) {
      // A server that is away is not painted: nothing is wrong with the app, and the row says the
      // same thing in ordinary ink — see downNote.
      const away = sync.status.failure.code === Code.CodeServerUnreachable
      return {
        tone: away ? 'down' : 'bad',
        title: failureWord(sync.status.failure.code),
        note: away ? downNote() : waitingNote(),
        action: t('account.retry'),
        act: syncNow,
      }
    }
    if (conflict.value) {
      return {
        tone: 'warn',
        title: t('sync.conflictIn', { name: conflictName.value }),
        note: t('sync.conflictNote'),
        action: t('sync.openWorkspace'),
        act: openWorkspace,
      }
    }
    return { tone: 'ok', title: t('sync.allSynced'), note: lastExchange(), action: t('sync.now'), act: syncNow }
  })

  function doNothing(): void {}

  function exchanging(): string {
    const sent = sync.status?.pushed ?? 0
    const got = sync.status?.pulled ?? 0
    if (!sent && !got) return ''
    return t('sync.exchanging', { sent: t('counts.changes', { n: sent }), got: String(got) })
  }

  function downNote(): string {
    const parts: string[] = []
    const at = sync.status?.roundAt ?? 0
    if (at) parts.push(t('sync.lastExchange', { when: formatAgo(at) }))
    if (waiting.value) parts.push(t('sync.notSent', { n: waiting.value }))
    const retryAt = sync.status?.retryAt ?? 0
    if (retryAt) parts.push(t('sync.retryIn', { when: formatIn(retryAt) }))
    return metaLine(...parts)
  }

  /** What is still on this device, for the refusals that are not about the server being away. */
  function waitingNote(): string {
    return waiting.value ? t('sync.notSent', { n: waiting.value }) : ''
  }

  function lastExchange(): string {
    const parts: string[] = []
    const at = sync.status?.roundAt ?? 0
    if (at) parts.push(t('sync.lastExchange', { when: formatAgo(at) }))
    if (linkedWorkspaces.value.length) parts.push(t('counts.workspaces', { n: linkedWorkspaces.value.length }))
    if (waiting.value) parts.push(t('sync.notSent', { n: waiting.value }))
    return metaLine(...parts)
  }

  function openWorkspace(): void {
    if (conflict.value) void workspaces.switch(conflict.value.workspaceId)
  }

  return { off, linkedWorkspaces, syncRow }
}
