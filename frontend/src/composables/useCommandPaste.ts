import { Kind } from '../../bindings/schemo/internal/convert/command'
import { textOf, t } from '../i18n'
import { looksLikeCommand } from '../lib/commandPaste'
import type { RequestSource } from '../lib/requestSource'
import { useToast } from './useToast'

/** A command pasted into the address field (curl and the like) is read into the request instead of
 *  landing in the field as text. What Go cannot read goes in as it was pasted; a command it read
 *  wrong is said in a toast. `pasted` runs once a command became the request. */
export function useCommandPaste(source: RequestSource, pasted: () => void) {
  const toast = useToast()

  async function onPaste(event: ClipboardEvent) {
    const input = event.target as HTMLInputElement
    const text = event.clipboardData?.getData('text/plain') ?? ''
    if (source.protocol || !looksLikeCommand(text)) return

    event.preventDefault()
    const read = await source.pasteCommand(text)
    const reading = read?.reading
    if (!reading || (reading.kind !== Kind.KindOK && reading.kind !== Kind.KindError)) {
      insertAtCaret(input, text)
      return
    }
    if (reading.kind === Kind.KindError) {
      toast.show(t('request.pasteFailed', { reason: textOf(`request.parseError.${reading.reason}`) }), 'error')
      return
    }
    pasted()
    const { undo } = read
    toast.show(t('request.pasteRecognised'), 'info', undo ? { label: t('request.pasteUndo'), run: undo } : null)
  }

  return { onPaste }
}

// The paste, as the field would have taken it: over the selection, with the caret after it.
function insertAtCaret(input: HTMLInputElement, text: string) {
  const from = input.selectionStart ?? input.value.length
  const to = input.selectionEnd ?? from
  input.setRangeText(text, from, to, 'end')
  input.dispatchEvent(new Event('input', { bubbles: true }))
}
