import { computed, watch } from 'vue'
import { usePersistedChoice } from './usePersistedChoice'
import { useSettings } from './useSettings'
import { loadCatalogue, locales, setLocale, systemLocale, t, type Locale } from '../i18n'
import { System } from '../../bindings/schemo/internal/app'
import { acceleratorOf } from '../lib/commands'
import { useCommands } from './useCommands'

export type Language = 'system' | Locale
const LANGUAGES: Language[] = ['system', ...locales]

const { settings, loadSettings, saveOrToast } = useSettings()
const { combo } = useCommands()

const language = usePersistedChoice<Language>(
  'schemo-lang',
  'lang',
  LANGUAGES,
  'system'
)
const systemLanguage = systemLocale()

function localeOf(next: Language): Locale {
  return next === 'system' ? systemLanguage : next
}

const locale = computed<Locale>(() => localeOf(language.value))

function applyLanguage() {
  void System.ApplyLanguage(
    {
      about: t('menu.about'),
      file: t('menu.file'),
      settings: t('menu.settingsItem'),
      checkUpdates: t('menu.checkUpdates'),
      closeWindow: t('menu.closeWindow'),
      // The system's own menu draws the accelerators, so what each command is bound to has to be
      // handed over rather than drawn: what a window resolves is not what the menu can read.
      settingsKey: acceleratorOf(combo('settings')),
      updateKey: acceleratorOf(combo('updates')),
    },
    {
      waiting: { title: t('signIn.waiting.title'), text: t('signIn.waiting.text') },
      done: { title: t('signIn.done.title'), text: t('signIn.done.text') },
      refused: { title: t('signIn.refused.title'), text: t('signIn.refused.text') },
      failed: t('signIn.failed'),
    },
  ).catch(() => {
    // Ignore bridge errors; menu items will retain current labels.
  })
}

let asked = 0

async function choose(next: Language) {
  const ticket = ++asked
  const wanted = localeOf(next)
  await loadCatalogue(wanted)
  if (ticket !== asked) return

  language.value = next
  setLocale(wanted)
  document.documentElement.lang = wanted
  applyLanguage()
}

export async function startLocale(): Promise<void> {
  await choose(language.value)

  // Rebinding changes the system menu's chords, so every window resends it.
  watch(() => settings.value?.shortcuts, () => applyLanguage(), { deep: true })

  // The stored language follows changes made in any window.
  watch(() => settings.value?.language, (stored) => {
    if (stored && LANGUAGES.includes(stored as Language) && stored !== language.value) void choose(stored as Language)
  }, { immediate: true })
  void loadSettings()
}

export function useLocale() {
  return {
    language,
    locale,
    async setLanguage(next: Language): Promise<boolean> {
      const before = locale.value
      await choose(next)
      // The window is already in the new language; a save that fails says so itself.
      void saveOrToast({ language: next })
      return before !== locale.value
    },
  }
}
