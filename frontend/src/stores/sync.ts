import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { Sync, type SyncStatus } from '../../bindings/schemo/internal/cloud'
import type { QueuedChange, SyncCounts, SyncWorkspace } from '../../bindings/schemo/internal/domain'
import { formatAgo, t } from '../i18n'
import { metaLine } from '../lib/format'

export const useSyncStore = defineStore('sync', () => {
  const status = ref<SyncStatus | null>(null)

  const workspaces = computed(() => status.value?.workspaces ?? [])
  const paused = computed(() => status.value?.paused ?? false)
  const linked = computed(() => workspaces.value.filter((one) => one.remoteId !== ''))
  const counts = computed<Record<string, SyncCounts | undefined>>(() => status.value?.counts ?? {})

  // How many changes are owed, from the counts: the list below describes only the oldest of them.
  const waitingCount = computed(() =>
    Object.values(counts.value).reduce(
      (sum, one) => sum + (one ? one.pending + one.sending + one.failed + one.parked : 0),
      0
    )
  )

  const waiting = computed(() => {
    const queued = status.value?.waiting ?? {}
    return workspaces.value.flatMap((workspace) =>
      (queued[workspace.id] ?? []).map((change: QueuedChange) => ({ workspace, change }))
    )
  })

  // Every call answers with the whole status; Go also pushes it on its own (see useSyncStatus).
  async function take(call: Promise<SyncStatus>) {
    status.value = await call
  }

  return {
    status,
    workspaces,
    paused,
    linked,
    counts,
    waitingCount,
    waiting,
    set: (next: SyncStatus) => (status.value = next),
    load: () => take(Sync.Status()),
    wake: () => Sync.Wake(),
    runRound: () => take(Sync.RunRound()),
    pause: () => take(Sync.Pause()),
    resume: () => take(Sync.Resume()),
  }
})

export function syncLine(workspaces: SyncWorkspace[], activeId: string, paused: boolean, waiting = 0): string {
  const linked = workspaces.filter((one) => one.remoteId !== '')
  const held = linked.find((one) => one.id === activeId) ?? linked[0]
  const pending = waiting ? t('sync.notSent', { n: waiting }) : ''
  if (paused) return metaLine(t('sync.paused'), pending)
  if (!held?.syncedAt) return pending || t('sync.local')
  return metaLine(t('sync.synced', { when: formatAgo(held.syncedAt) }), pending)
}
