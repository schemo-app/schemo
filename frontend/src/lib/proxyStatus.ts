import { ProxyMode } from '../../bindings/schemo/internal/domain'
import type { ProxyProbe, ProxySettings } from '../../bindings/schemo/internal/domain'
import { t } from '../i18n'

export type ProxyHealth = 'idle' | 'ok' | 'fail'

/** Reached is any answer but 407: a proxy may refuse the test's host and still serve its own ones.
 *  Grey while requests go direct — a system mode with nothing in the environment probes empty. */
export function proxyHealth(proxy: ProxySettings, probe: ProxyProbe | null): ProxyHealth {
  if (!probe || !proxyActive(proxy)) return 'idle'
  if (probe.ok) return 'ok'
  if (probe.error || probe.needsAuth || probe.needsTls) return 'fail'
  return probe.status ? 'ok' : 'idle'
}

/** The test's answer in words, the same in the settings pane and on the status bar. */
export function proxyProbeText(probe: ProxyProbe, destination: string): string {
  if (probe.ok) return t('settings.proxy.probeOk', { ms: String(probe.millis) })
  if (probe.needsAuth) return t('settings.proxy.probeAuth')
  if (probe.needsTls) return t('settings.proxy.probeTls')
  if (probe.error) return probe.error
  return t('settings.proxy.probeRefused', {
    destination: destination || 'example.com:443',
    status: String(probe.status),
  })
}

// The rail and the page's head draw the same sentence.

export function proxyActive(proxy: ProxySettings | null | undefined): boolean {
  if (!proxy) return false
  if (proxy.mode === ProxyMode.ProxyOff) return false
  if (proxy.mode === ProxyMode.ProxyManual) return Boolean(proxy.host)
  return true
}

/** Where a custom proxy is dialled, written as Go writes it; empty while there is no host. */
export function proxyAddress(proxy: ProxySettings): string {
  if (!proxy.host) return ''
  const host = proxy.host.includes(':') ? `[${proxy.host}]` : proxy.host
  return `${host}:${proxy.port || proxy.defaultPort}`
}

/** The status bar's short reading of the same choice. */
export function proxyBarText(proxy: ProxySettings): string {
  if (proxy.mode === ProxyMode.ProxyOff) return t('status.proxyOff')
  if (proxy.mode === ProxyMode.ProxyManual) {
    const address = proxyAddress(proxy)
    return address ? t('status.proxyAddress', { address }) : t('status.proxyCustom')
  }
  return t('status.proxySystem')
}

/** Empty until the settings load, rather than guessing a mode. */
export function proxyLine(proxy: ProxySettings | null | undefined): string {
  if (!proxy) return ''
  switch (proxy.mode) {
    case ProxyMode.ProxyManual:
      return proxy.host
        ? t('settings.proxyStatus.manual', { host: proxy.host })
        : t('settings.proxyStatus.off')
    case ProxyMode.ProxyOff:
      return t('settings.proxyStatus.off')
    default:
      return t('settings.proxyStatus.system')
  }
}
