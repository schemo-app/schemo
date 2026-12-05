import { computed, ref } from 'vue'
import { System } from '@wailsio/runtime'

import { platformFromAgent, type Platform } from '../lib/platform'

export type { Platform }

const platform = ref<Platform>(platformFromAgent())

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
