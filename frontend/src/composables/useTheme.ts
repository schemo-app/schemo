import { computed, watch } from 'vue'
import { usePreferredDark } from '@vueuse/core'
import { usePersistedChoice } from './usePersistedChoice'
import { useSettings } from './useSettings'
import { Theme as DomainTheme } from '../../bindings/schemo/internal/domain'

export type Theme = DomainTheme

const THEMES = Object.values(DomainTheme).filter((one) => one !== DomainTheme.$zero)

type ViewTransition = { skipTransition(): void }
type TransitionDocument = Document & { startViewTransition?: (cb: () => void) => ViewTransition }

const theme = usePersistedChoice<Theme>('schemo-theme', 'theme', THEMES, DomainTheme.ThemeSystem)
const systemIsDark = usePreferredDark()

const isDark = computed(() =>
    theme.value === DomainTheme.ThemeSystem ? systemIsDark.value : theme.value === DomainTheme.ThemeDark
)

let running: ViewTransition | null = null

function paint(dark: boolean): void {
  document.documentElement.classList.toggle('dark', dark)
  document.documentElement.classList.toggle('light', !dark)
}

function apply(dark: boolean, animate: boolean): void {
  const start = (document as TransitionDocument).startViewTransition?.bind(document)
  if (!animate || !start) {
    paint(dark)
    return
  }

  running?.skipTransition()
  running = start((): void => paint(dark))
}

function choose(next: Theme): boolean {
  const before = isDark.value
  theme.value = next
  return isDark.value !== before
}

watch(systemIsDark, (dark) => {
  if (theme.value === DomainTheme.ThemeSystem) apply(dark, true)
})

const { settings, loadSettings, saveOrToast } = useSettings()

// The stored theme follows changes made in any window.
watch(() => settings.value?.theme, (stored) => {
  if (stored && stored !== theme.value && choose(stored)) apply(isDark.value, true)
})

void loadSettings()

apply(isDark.value, false)

export function useTheme() {
  return {
    theme,
    setTheme(next: Theme): void {
      const fading = choose(next)
      void saveOrToast({ theme: next }).finally(() => {
        if (fading) apply(isDark.value, true)
      })
    },
  }
}
