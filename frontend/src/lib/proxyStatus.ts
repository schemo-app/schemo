import { ProxyMode } from '../../bindings/schemo/internal/domain'
import type { ProxySettings } from '../../bindings/schemo/internal/domain'
import { t } from '../i18n'

// The rail and the page's head draw the same sentence.

export function proxyActive(proxy: ProxySettings | null | undefined): boolean {
  if (!proxy) return false
  if (proxy.mode === ProxyMode.ProxyOff) return false
  if (proxy.mode === ProxyMode.ProxyManual) return Boolean(proxy.host)
  return true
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
