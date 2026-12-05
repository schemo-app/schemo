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
