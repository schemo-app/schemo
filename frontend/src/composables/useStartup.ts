import { computed, onMounted, ref } from 'vue'
import { useEventListener } from '@vueuse/core'
import { System } from '../../bindings/schemo/internal/app'
import type { StartupStatus } from '../../bindings/schemo/internal/desktop'
import { t, te } from '../i18n'
import { callOrToast } from '../lib/calls'
import { hideSplash } from '../lib/splash'
import { useCollectionsStore } from '../stores/collections'
import { useEnvironmentsStore } from '../stores/environments'
import { useRecordsStore } from '../stores/records'
import { useAccount } from './useAccount'
import { usePlan } from './usePlan'
import { useSessionPersistence } from './useSessionPersistence'

/** The window's start: whether the backend came up, what failed when it did not, and loading the
 *  session once it did. The splash stays until the first answer is in, either way. */
export function useStartup() {
  const records = useRecordsStore()
  const collections = useCollectionsStore()
  const environments = useEnvironmentsStore()
  const { loadPlan, refreshPlan } = usePlan()
  const { checkServer } = useAccount()
  const loadSession = useSessionPersistence(records, environments)

  const status = ref<StartupStatus | null>(null)
  const retrying = ref(false)
  const ready = computed(() => status.value?.ready === true)

  const title = computed(() => {
    const kind = status.value?.failure?.kind
    const key = `startup.failed.${kind}`
    return kind && te(key) ? t(key) : t('startup.title')
  })

  // A data folder the system refused has nothing to open and no path worth showing.
  const folderRefused = computed(() => status.value?.failure?.kind === 'data-dir')

  async function initializeSession() {
    void checkServer()
    await Promise.all([
      callOrToast(loadSession(), 'startup.readFailed'),
      loadPlan(),
      collections.load(),
    ])
  }

  async function retry() {
    retrying.value = true
    try {
      status.value = (await callOrToast(System.RetryInit(), 'startup.readFailed')) ?? status.value
      if (ready.value) await initializeSession()
    } finally {
      retrying.value = false
    }
  }

  onMounted(async () => {
    try {
      status.value = (await callOrToast(System.StartupStatus(), 'startup.readFailed')) ?? null
      if (ready.value) await initializeSession()
    } finally {
      hideSplash()
    }
  })

  // A plan is bought in the browser, so coming back to the app is when it may have changed.
  useEventListener(window, 'focus', () => {
    if (ready.value) void refreshPlan()
  })

  return { status, ready, retrying, title, folderRefused, retry }
}
