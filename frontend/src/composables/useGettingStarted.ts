import { computed } from 'vue'
import { useSetting, useSettings } from './useSettings'
import { WELCOME_STEPS } from '../lib/welcomeCards'

// Both the walked steps and the dismissal live in the settings, so they outlive the window.
const onboarding = useSetting('onboarding')
const { saveOrToast } = useSettings()

const walked = (key: string) => (onboarding.value.done ?? []).includes(key)

/** Writes down that a step has been walked. Go keeps the steps it knows and drops the repeats, so
 *  a place that may fire twice needs no guard of its own. */
export function markStep(key: string): void {
  if (walked(key)) return
  void saveOrToast({ onboarding: { done: [...(onboarding.value.done ?? []), key] } })
}

/** The getting-started checklist as the window reads it. */
export function useGettingStarted() {
  const count = computed(() => WELCOME_STEPS.filter((step) => walked(step.key)).length)
  const percent = computed(() => Math.round((count.value / WELCOME_STEPS.length) * 100))

  /** Once the card is put away it is gone; the Help menu opens the overview from then on. */
  const hidden = computed(() => onboarding.value.dismissed)

  function dismiss(): void {
    void saveOrToast({ onboarding: { dismissed: true } })
  }

  return { onboarding, walked, count, percent, hidden, mark: markStep, dismiss }
}
