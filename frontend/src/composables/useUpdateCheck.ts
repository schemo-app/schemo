import { computed, onMounted, ref } from 'vue'
import { createSharedComposable } from '@vueuse/core'
import { Updates, type UpdateStatus } from '../../bindings/schemo/internal/desktop'
import { describeFailure, failureText, t as tr } from '../i18n'
import { useWailsEvent } from './useWailsEvent'

type TransferPhase = 'downloading' | 'downloaded' | 'installing'
type UpdatePhase = TransferPhase | 'idle' | 'checking' | 'uptodate' | 'available' | 'error'

function updatePhase({ phase, checkedAt, available }: UpdateStatus): UpdatePhase {
  switch (phase) {
    case 'downloading':
    case 'downloaded':
    case 'installing':
      return phase
    default:
      if (!checkedAt) return 'idle'
      return available ? 'available' : 'uptodate'
  }
}

// One state per window however many views draw it — the settings window draws it twice — and its
// listeners live as long as any of them does.
const useUpdateState = createSharedComposable(() => {
  const status = ref<UpdateStatus | null>(null)
  const phase = ref<UpdatePhase>('idle')
  const error = ref('')
  const latest = computed(() => status.value?.latest ?? '')
  const available = computed(() => status.value?.available ?? false)
  const notes = computed(() => status.value?.notes ?? [])
  const checkedAt = computed(() => status.value?.checkedAt ?? 0)
  const development = computed(() => status.value?.development ?? false)
  let checking = false
  // Bumped by every status Go pushes: a read started before it answers with something older.
  let revision = 0

  function apply(info: UpdateStatus | null): void {
    if (!info) return
    status.value = info
    error.value = ''
    phase.value = updatePhase(info)
  }

  function fail(message: string): void {
    error.value = message
    phase.value = 'error'
  }

  async function load(): Promise<void> {
    const before = revision
    try {
      const info = await Updates.Status()
      if (revision === before) apply(info)
    } catch {
      // The window keeps the last update state it received.
    }
  }

  async function check(): Promise<void> {
    if (checking || phase.value === 'downloading' || phase.value === 'installing') return
    checking = true
    const before = revision
    phase.value = 'checking'
    error.value = ''
    try {
      const info = await Updates.Check()
      if (revision === before) apply(info)
    } catch {
      if (revision === before) fail(tr('errors.updateCheckFailed'))
    } finally {
      checking = false
    }
  }

  async function install(): Promise<void> {
    if (!available.value || phase.value === 'downloading' || phase.value === 'installing') return
    phase.value = 'installing'
    error.value = ''
    try {
      await Updates.Install(latest.value)
    } catch (failure) {
      fail(tr('errors.updateFailed', { error: describeFailure(failure) }))
    }
  }

  async function skip(): Promise<void> {
    try {
      apply(await Updates.Skip())
    } catch (failure) {
      fail(tr('errors.updateFailed', { error: describeFailure(failure) }))
    }
  }

  function openWindow(): void {
    Updates.ShowWindow()
  }

  /** Runs a check the menu or the window's key parked for the updates page: the page takes it as
   *  it mounts, or the moment it hears `update-check` while already open. */
  async function checkIfRequested(): Promise<void> {
    try {
      if (await Updates.TakeRequest()) void check()
    } catch {
      // A failed take leaves the page to its own button: nothing to report about it.
    }
  }

  useWailsEvent('update-changed', (event) => {
    revision++
    apply(event.data)
  })
  useWailsEvent('wails:updater:error', (event) => {
    if (event.data.stage === 'check' || phase.value !== 'installing') return
    revision++
    const message = failureText({ code: event.data.message }) ?? event.data.message
    fail(tr('errors.updateFailed', { error: message }))
  })

  return {
    phase,
    latest,
    available,
    notes,
    checkedAt,
    error,
    development,
    load,
    check,
    install,
    skip,
    openWindow,
    checkIfRequested,
  }
})

/** The update state every window draws, refreshed from Go as the view mounts. */
export function useUpdateCheck() {
  const { load, ...state } = useUpdateState()
  onMounted(load)
  return state
}
