import { defineStore } from 'pinia'
import { computed, onScopeDispose, ref } from 'vue'
import type { CancellablePromise } from '@wailsio/runtime/cancellable'
import { callOrToast, runOrToast } from '../lib/calls'
import { Cookies } from '../../bindings/schemo/internal/request'
import { CookieOrigin } from '../../bindings/schemo/internal/domain'
import type { JarCookie, JarDomain } from '../../bindings/schemo/internal/domain'
import { useWorkspaceSnapshot } from '../composables/useWorkspaceSnapshot'
import { useChangedEvent } from '../composables/useWailsEvent'
import { domainLabel } from '../lib/responseCookies'
import { useWorkspacesStore } from './workspaces'

export const useCookiesStore = defineStore('cookies', () => {
  const workspaces = useWorkspacesStore()
  const sheetOpen = ref(false)
  const snapshot = useWorkspaceSnapshot<JarDomain[]>([])
  const domains = snapshot.state
  // A domain name, not an id: it may name a domain with no cookies yet, so they can be added.
  const domain = ref('')
  // The edit form's own copy: nothing reaches the jar until it is saved.
  const editing = ref<JarCookie | null>(null)

  const current = computed(() => domains.value.find((level) => level.domain === domain.value) ?? null)
  const rows = computed(() => current.value?.cookies ?? [])
  const blocked = computed(() => current.value?.blocked ?? false)

  // The manager opens on the domain the jar keeps an address's cookies under. Go names it: that is
  // the jar's key, not the address's host with its port and user.
  async function openManager(address = '') {
    sheetOpen.value = true
    const host = address ? await callOrToast(Cookies.DomainOf(address), 'cookies.readFailed') : ''
    await load(host ?? '')
  }

  function closeSheet() {
    sheetOpen.value = false
    editing.value = null
  }

  async function reset() {
    snapshot.reset()
    domain.value = ''
    editing.value = null
    if (sheetOpen.value) await load()
  }

  // The host asked for is kept even when the read fails or finds no cookies for it.
  async function load(host = '') {
    if (host) domain.value = host
    const signal = snapshot.signal()
    const jar = await callOrToast(snapshot.take(Cookies.Jar().then(jar => jar ?? [])), 'cookies.readFailed')
    if (!jar || signal.aborted || domains.value !== jar) return
    if (!domain.value) domain.value = jar[0]?.domain ?? ''
  }

  // Picking a domain, even the one on screen, closes the form: a form left open on one domain must
  // not save into another.
  function select(next: string) {
    editing.value = null
    domain.value = next
  }

  // A write that landed is followed by a fresh read of the jar: Go's answer is the only state.
  async function write(call: CancellablePromise<unknown>): Promise<boolean> {
    const signal = snapshot.signal()
    if (!(await runOrToast(call.cancelOn(signal), 'cookies.writeFailed')) || signal.aborted) return false
    await load()
    return !signal.aborted
  }

  async function setBlocked(value: boolean) {
    if (domain.value) await write(Cookies.SetBlocked(domain.value, value))
  }

  function edit(cookie: JarCookie) {
    editing.value = { ...cookie }
  }

  // A cookie typed by hand is host-only: no leading dot in its domain. It starts on the domain on
  // screen, and an empty jar has none: the form asks for it.
  function blank(): JarCookie {
    return {
      id: '',
      domain: domain.value,
      name: '',
      value: '',
      path: '/',
      secure: true,
      sameSite: 'Lax',
      origin: CookieOrigin.CookieByHand,
      hostOnly: true,
      writtenAt: Date.now(),
    }
  }

  function beginNew() {
    editing.value = blank()
  }

  // A row typed into the domain's table: the rest is what a hand-made cookie starts with.
  async function add(name: string, value: string): Promise<boolean> {
    return write(Cookies.Save({ ...blank(), name, value }))
  }

  // A name or value changed in its row, without the form. Go reads how far the cookie reaches off
  // the leading dot, so the domain goes back written the way the form writes it.
  async function change(cookie: JarCookie, patch: Pick<Partial<JarCookie>, 'name' | 'value'>) {
    await write(Cookies.Save({ ...cookie, ...patch, domain: domainLabel(cookie.domain, cookie.hostOnly) }))
  }

  function cancelEdit() {
    editing.value = null
  }

  async function save(cookie: JarCookie) {
    const form = editing.value
    if (await write(Cookies.Save(cookie)) && editing.value === form) editing.value = null
  }

  async function remove(id: string) {
    await write(Cookies.Delete(id))
  }

  // The domain on screen goes with its cookies and its flag; the rail falls to the first one left.
  async function removeDomain() {
    const host = domain.value
    const signal = snapshot.signal()
    if (!host) return
    if (!(await runOrToast(Cookies.DeleteDomain(host).cancelOn(signal), 'cookies.writeFailed')) || signal.aborted) return
    if (domain.value === host) {
      domain.value = ''
      editing.value = null
    }
    await load()
  }

  // A response, another window or sync changed the jar: an open manager reads it again.
  useChangedEvent(['cookie', 'jar_domain'], () => {
    if (sheetOpen.value) void load()
  }, () => workspaces.activeId)

  onScopeDispose(() => {
    domain.value = ''
    editing.value = null
  })

  return {
    sheetOpen,
    domains,
    domain,
    editing,
    current,
    rows,
    blocked,
    openManager,
    closeSheet,
    reset,
    load,
    select,
    setBlocked,
    edit,
    beginNew,
    add,
    change,
    cancelEdit,
    save,
    remove,
    removeDomain,
  }
})
