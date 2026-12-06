import { computed, onMounted, ref, watch } from 'vue'
import { ProxyMode, type EnvEntry, type ProxyProbe, type ProxyProtocol } from '../../bindings/schemo/internal/domain'
import { Settings } from '../../bindings/schemo/internal/workspace'
import { proxyProbeText } from '../lib/proxyStatus'
import { useSetting, useSettings, type SettingsPatch } from './useSettings'
import { useSheetNotice } from './useSheetNotice'

/** The proxy settings and their one way of being written. */
export function useProxySettings() {
  const { save } = useSettings()
  const { withNotice } = useSheetNotice()
  const proxy = useSetting('proxy')

  // A refusal is drawn rather than swallowed: a control that quietly does nothing is one nobody can
  // tell from a control that is broken.
  async function write(patch: SettingsPatch['proxy']) {
    await withNotice(() => save({ proxy: patch }))
  }

  return { proxy, write, save, withNotice }
}

/** The manual proxy's fields: held while they are typed into, written on Enter or blur, and put
 *  back from the settings whenever an answer arrives. */
export function useProxyFields() {
  const { proxy, write, save, withNotice } = useProxySettings()
  const { revealProxyPassword } = useSettings()

  const host = ref('')
  const port = ref('')
  const user = ref('')
  const password = ref('')
  const passwordTouched = ref(false)
  const shown = ref(false)
  const authShown = ref(false)

  watch(proxy, syncFields, { immediate: true })

  function syncFields() {
    host.value = proxy.value.host
    port.value = String(proxy.value.port || '')
    user.value = proxy.value.user
    password.value = ''
    passwordTouched.value = false
    shown.value = false
    authShown.value = Boolean(proxy.value.user || proxy.value.hasPassword)
  }

  function toggleAuth(on: boolean) {
    authShown.value = on
    if (!on) void write({ user: '', password: '' })
  }

  function pickProtocol(value: string) {
    void write({ protocol: value as ProxyProtocol })
  }

  // What a whole address pasted into the field comes to. Go reads it apart — it is an outside format,
  // and a second reader of it here would be a second answer — the fields follow the patch.
  async function commitHost() {
    const wanted = host.value.trim()
    if (wanted === proxy.value.host) return
    if (!wanted.includes('://') && !wanted.includes('@')) {
      void write({ host: wanted })
      return
    }
    await withNotice(async () => save({ proxy: await Settings.ParseProxyAddress(wanted) }))
  }

  function commitPort() {
    const wanted = Number.parseInt(port.value.trim() || '0', 10)
    if (!Number.isFinite(wanted) || wanted === proxy.value.port) return
    void write({ port: wanted })
  }

  function commitUser() {
    const wanted = user.value.trim()
    if (wanted !== proxy.value.user) void write({ user: wanted })
  }

  function commitPassword() {
    if (passwordTouched.value) void write({ password: password.value })
  }

  async function toggleShown() {
    if (shown.value) {
      shown.value = false
      return
    }
    await withNotice(async () => {
      password.value = await revealProxyPassword()
      passwordTouched.value = false
      shown.value = true
    })
  }

  return {
    host, port, user, password, passwordTouched, shown, authShown,
    toggleAuth, pickProtocol, commitHost, commitPort, commitUser, commitPassword, toggleShown,
  }
}

/** The proxy variables of the environment the app was started in, read when the pane opens: a fact
 *  about the machine, not a preference. */
export function useProxyEnvironment() {
  const { write, save, withNotice } = useProxySettings()
  const environment = ref<EnvEntry[]>([])

  onMounted(async () => {
    try {
      environment.value = (await Settings.ProxyEnvironment()) ?? []
    } catch {
      // Nothing to do: the table is a fact about the machine and the pane works without it.
    }
  })

  // What the environment names, taken over by hand: the address is read as any pasted one is, and
  // the mode follows it — the point of the link is that the fields are what the environment was.
  async function takeFromEnvironment() {
    const held = environment.value.find((one) => one.key === 'HTTP_PROXY' && one.value)
    if (!held) {
      void write({ mode: ProxyMode.ProxyManual })
      return
    }
    await withNotice(async () =>
      save({ proxy: { ...(await Settings.ParseProxyAddress(held.value)), mode: ProxyMode.ProxyManual } })
    )
  }

  return { environment, takeFromEnvironment }
}

/** The one thing on this screen that talks to the machine: a tunnel through the proxy, opened and
 *  closed. Nothing travels through it. */
export function useProxyProbe() {
  const { proxy, withNotice } = useProxySettings()

  const probing = ref(false)
  const probe = ref<ProxyProbe | null>(null)
  const destination = ref('')

  // An answer belongs to the settings it was asked with: it goes when they change, and one that
  // arrives after that is dropped.
  watch(proxy, () => {
    probe.value = null
  })

  async function test() {
    probing.value = true
    probe.value = null
    const asked = proxy.value
    await withNotice(async () => {
      const answer = await Settings.TestProxy(destination.value.trim())
      if (proxy.value === asked) probe.value = answer
    })
    probing.value = false
  }

  const probeLine = computed(() => (probe.value ? proxyProbeText(probe.value, destination.value.trim()) : ''))

  return { probing, probe, destination, test, probeLine }
}
