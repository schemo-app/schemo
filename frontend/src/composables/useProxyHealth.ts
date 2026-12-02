import { computed, ref, watch } from 'vue'
import { useDebounceFn } from '@vueuse/core'
import { Settings } from '../../bindings/schemo/internal/workspace'
import type { ProxyProbe } from '../../bindings/schemo/internal/domain'
import { proxyActive, proxyHealth } from '../lib/proxyStatus'
import { useSetting } from './useSettings'

/**
 * Whether the proxy answered the last time it was asked. The ask is the settings pane's own test:
 * a tunnel to example.com opened and closed, with nothing sent through it.
 */
export function useProxyHealth() {
  const proxy = useSetting('proxy')
  const probe = ref<ProxyProbe | null>(null)
  // An answer to settings that have changed since is dropped.
  let asked = 0

  async function check(): Promise<void> {
    const mine = ++asked
    if (!proxyActive(proxy.value)) {
      probe.value = null
      return
    }
    try {
      const answer = await Settings.TestProxy('')
      if (mine === asked) probe.value = answer
    } catch {
      if (mine === asked) probe.value = null
    }
  }

  const checkSoon = useDebounceFn(check, 400)
  // Only what the tunnel depends on asks again: renaming a bypass host does not.
  watch(
    () => {
      const { mode, protocol, host, port, user, hasPassword } = proxy.value
      return [mode, protocol, host, port, user, hasPassword].join('|')
    },
    () => void checkSoon(),
    { immediate: true }
  )

  const health = computed(() => proxyHealth(proxy.value, probe.value))
  return { probe, health, check }
}
