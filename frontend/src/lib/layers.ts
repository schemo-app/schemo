/** Whether a dialog, a menu or a popover is open over the window: the keys are its own then. */
export function isCovered(): boolean {
  return !!document.querySelector('[role="dialog"],[role="alertdialog"],[role="menu"],[role="listbox"]')
}

/** Whether an event came from an editable field, which keeps its own keys. */
export function isTyping(target: EventTarget | null): boolean {
  const el = target as HTMLElement | null
  if (!el?.tagName) return false
  return el.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName)
}
