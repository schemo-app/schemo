import { computed, ref } from 'vue'
import { Browser } from '@wailsio/runtime'
import { Account, type AccountStatus } from '../../bindings/schemo/internal/cloud'
import type { Session } from '../../bindings/schemo/internal/domain'
import { describeFailure, formatCheckedAt, failureText } from '../i18n'
import { usePlan } from './usePlan'
import { useWailsEvent } from './useWailsEvent'

const { refreshPlan } = usePlan()

const state = ref<AccountStatus | null>(null)
const sessions = ref<Session[]>([])
const failure = ref('')
const busy = ref(false)

const signInOpen = ref(false)
const signOutOpen = ref(false)
const deleteOpen = ref(false)

const reachability = computed(() => state.value?.reachability ?? null)
const reachChecked = computed(() => reachability.value?.checked === true)
const reachable = computed(() => reachability.value?.reachable === true)

const serverDown = computed(() => state.value?.signedIn === true && reachChecked.value && !reachable.value)

const syncing = ref(false)

const lastReach = computed(() => {
  const at = reachability.value?.at
  if (!at) return ''
  const when = new Date(at)
  if (Number.isNaN(when.getTime()) || when.getFullYear() < 2000) return ''
  return formatCheckedAt(when.getTime())
})

useWailsEvent('account:changed', (event) => {
  const arriving = event.data as AccountStatus | null
  if (!arriving) return
  state.value = arriving
  failure.value = arriving.failure ? (failureText(arriving.failure) ?? '') : ''
})

export function useAccount() {
  return {
    state,
    lastReach,
    serverDown,
    syncing,
    sessions,
    failure,
    busy,
    signInOpen,
    openSignIn,
    closeSignIn,
    signOutOpen,
    openSignOut,
    closeSignOut,
    deleteOpen,
    openDelete,
    closeDelete,
    loadAccount,
    checkServer,
    beginSignIn,
    cancelSignIn,
    setServer,
    checkAddress,
    signOut,
    deleteAccount,
    loadSessions,
    openPanel,
  }
}

async function loadAccount(): Promise<void> {
  try {
    state.value = await Account.Status()
  } catch {
    // Unhandled error leaves state as signed out
  }
}

// A call whose refusal is the account pane's to word: the sentence lands in `failure`, and the
// answer is undefined.
async function attempt<T>(call: Promise<T>): Promise<T | undefined> {
  try {
    return await call
  } catch (error) {
    failure.value = describeFailure(error)
    return undefined
  }
}

// Most calls answer with the whole account status; this takes it and says whether it came.
async function take(call: Promise<AccountStatus>): Promise<boolean> {
  const next = await attempt(call)
  if (next) state.value = next
  return next !== undefined
}

/** Checks the server's reachability, and refreshes the plan beside it. */
async function checkServer(): Promise<void> {
  if (syncing.value) return
  void refreshPlan()
  syncing.value = true
  if (!state.value) await loadAccount()
  await take(Account.Check())
  syncing.value = false
}

function openSignIn(): void {
  signInOpen.value = true
  void loadAccount()
}

function closeSignIn(): void {
  signInOpen.value = false
}

function openSignOut(): void {
  signOutOpen.value = true
}

function closeSignOut(): void {
  signOutOpen.value = false
}

function openDelete(): void {
  deleteOpen.value = true
}

function closeDelete(): void {
  deleteOpen.value = false
}

/** Starts the sign-in in the browser against the given server. */
async function beginSignIn(server: string): Promise<void> {
  busy.value = true
  failure.value = ''
  await take(Account.Begin(server))
  busy.value = false
}

async function cancelSignIn(): Promise<void> {
  signInOpen.value = false
  await take(Account.Cancel())
}

/** Points the account at another server; answers whether it took. */
async function setServer(server: string): Promise<boolean> {
  if (!(await take(Account.SetServer(server)))) return false
  failure.value = ''
  return true
}

/** Checks the address is a server this app can sign in to, storing nothing; answers the refusal or ''. */
async function checkAddress(server: string): Promise<string> {
  failure.value = ''
  try {
    await Account.CheckServer(server)
    return ''
  } catch (error) {
    return describeFailure(error)
  }
}

/** Opens the account panel in the browser. Go resolves the address: the stored row keeps "" for the default server. */
function openPanel(): void {
  const address = state.value?.address
  if (address) void Browser.OpenURL(address)
}

/** Signs out on this machine; `wipe` also deletes what the device holds of the account. */
async function signOut(wipe = false): Promise<void> {
  signOutOpen.value = false
  if (await take(Account.SignOut(wipe))) sessions.value = []
}

/** Deletes the cloud account, then the local copy; a refusal leaves this device untouched. */
async function deleteAccount(): Promise<void> {
  deleteOpen.value = false
  if (await take(Account.Delete())) sessions.value = []
}

/** The account's sessions; a failed read leaves the list from the last one. */
async function loadSessions(): Promise<void> {
  try {
    sessions.value = (await Account.Sessions()) ?? []
  } catch {
    // Nothing to do: the list that is drawn is the one from the last read.
  }
}

