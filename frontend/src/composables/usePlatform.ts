import { computed, ref } from 'vue'
import { System } from '@wailsio/runtime'

export type Platform = 'darwin' | 'windows' | 'linux'

function fromAgent(userAgent: string): Platform {
  if (/Windows/i.test(userAgent)) return 'windows'
  if (/Android|Linux|X11/i.test(userAgent)) return 'linux'
  return 'darwin'
}

const platform = ref<Platform>(fromAgent(navigator.userAgent))

System.Environment()
  .then((env) => {
    if (env.OS) platform.value = env.OS as Platform
  })
  .catch(() => {})

export function usePlatform() {
  const mac = () => platform.value === 'darwin'

  return {
    isMac: computed(mac),
    customTitlebar: computed(() => platform.value === 'windows' || platform.value === 'linux'),
    shortcut: (key: string) => (mac() ? `⌘${key}` : `Ctrl+${key}`),
    keyLabel: (key: 'enter' | 'delete') =>
      mac() ? (key === 'enter' ? '↩' : '⌫') : key === 'enter' ? 'Enter' : 'Delete',
  }
}
