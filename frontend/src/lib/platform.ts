export type Platform = 'darwin' | 'windows' | 'linux'

/**
 * The OS the window runs on, read from the webview's user agent. It is known before the first paint,
 * which the window's look needs; Go's answer (System.Environment) replaces it once it arrives.
 */
export function platformFromAgent(userAgent = navigator.userAgent): Platform {
  if (/Windows/i.test(userAgent)) return 'windows'
  if (/Android|Linux|X11/i.test(userAgent)) return 'linux'
  return 'darwin'
}

/** Marks the root with the platform, for the styles that differ by OS. */
export function markPlatform(platform: Platform = platformFromAgent()): void {
  const root = document.documentElement
  root.toggleAttribute('data-mac', platform === 'darwin')
  root.toggleAttribute('data-linux', platform === 'linux')
}
