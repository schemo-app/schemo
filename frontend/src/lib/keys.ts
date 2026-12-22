/**
 * Whether a key press belongs to an input method that is still composing text: the Enter that picks a
 * candidate must not also commit the field. WebKit delivers that Enter after `compositionend`, with
 * `isComposing` already false, so its 229 key code is checked as well.
 */
export function isComposing(event: KeyboardEvent): boolean {
  return event.isComposing || event.keyCode === 229
}

/** Whether a key press is an Enter that commits rather than one that confirms an IME candidate.
 *  Templates write the same check as `@keydown.enter="!isComposing($event) && commit()"`. */
export function isCommitEnter(event: KeyboardEvent): boolean {
  return event.key === 'Enter' && !isComposing(event)
}

/** Carries out Tab by hand for a field that is taken away once it is left: a dialog would otherwise answer
 *  the field's removal by taking the focus itself. */
export function passFocus(event: KeyboardEvent): void {
  event.preventDefault()
  const field = event.target as HTMLElement
  const around = field.closest('[role="dialog"]') ?? document.body
  const stops = Array.from(around.querySelectorAll<HTMLElement>('a[href], button, input, select, textarea, [tabindex]'))
    .filter((one) => one === field || (one.tabIndex >= 0 && !one.matches(':disabled') && one.offsetParent !== null))
  const at = stops.indexOf(field) + (event.shiftKey ? -1 : 1)
  stops.at(at % stops.length)?.focus()
}
