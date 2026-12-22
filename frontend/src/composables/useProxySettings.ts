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

/** A text field over a stored value. Until `release`, what is typed into it outlives the answers that
 *  come meanwhile; `reset` puts the stored value back. */
function heldField(stored: () => string) {
  const text = ref('')
  let given = ''
  function follow() {
    if (text.value === given) reset()
  }
  function reset() {
    text.value = given = stored()
  }
  function release() {
    given = text.value
  }
  return { text, follow, reset, release }
}

const MAX_PORT = 65535

/** The manual proxy's fields: held while they are typed into, written on Enter or blur, and put
 *  back from the settings whenever an answer arrives. */
export function useProxyFields() {
  const { proxy, write, save, withNotice } = useProxySettings()
  const { revealProxyPassword } = useSettings()

  const host = heldField(() => proxy.value.host)
  const port = heldField(() => String(proxy.value.port || ''))
  const user = heldField(() => proxy.value.user)
  const password = ref('')
  const passwordTouched = ref(false)
  const shown = ref(false)
  const authShown = ref(false)

  watch(proxy, syncFields, { immediate: true })

  function syncFields() {
    for (const field of [host, port, user]) field.follow()
    if (!passwordTouched.value) {
      password.value = ''
      shown.value = false
    }
    // The switch may be on over a pair nobody has filled in yet.
    if (proxy.value.user || proxy.value.hasPassword) authShown.value = true
  }

  function toggleAuth(on: boolean) {
    authShown.value = on
    if (on) return
    user.release()
    passwordTouched.value = false
    void write({ user: '', password: '' })
  }

  function pickProtocol(value: string) {
    void write({ protocol: value as ProxyProtocol })
  }

  // What a whole address pasted into the field comes to. Go reads it apart — it is an outside format,
  // and a second reader of it here would be a second answer — the fields follow the patch.
  async function commitHost() {
    const wanted = host.text.value.trim()
    if (wanted === proxy.value.host) {
      host.reset()
      return
    }
    host.release()
    if (!wanted.includes('://') && !wanted.includes('@')) {
      void write({ host: wanted })
      return
    }
    await withNotice(async () => save({ proxy: await Settings.ParseProxyAddress(wanted) }))
  }

  function commitPort() {
    const typed = port.text.value.trim()
    const wanted = Number(typed)
    if (!/^\d*$/.test(typed) || wanted > MAX_PORT || wanted === proxy.value.port) {
      port.reset()
      return
    }
    port.release()
    void write({ port: wanted })
  }

  function commitUser() {
    const wanted = user.text.value.trim()
    if (wanted === proxy.value.user) {
      user.reset()
      return
    }
    user.release()
    void write({ user: wanted })
  }

  function commitPassword() {
    if (!passwordTouched.value) return
    passwordTouched.value = false
    void write({ password: password.value })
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
    host: host.text, port: port.text, user: user.text, password, passwordTouched, shown, authShown,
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
    const named = (key: string) => environment.value.find((one) => one.key === key && one.value)
    const held = named('HTTP_PROXY') ?? named('HTTPS_PROXY')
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
