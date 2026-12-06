import { computed, ref } from 'vue'
import type { RecordView } from '../lib/requestRecord'
import { unescapeJsonUnicode } from '../lib/json'
import { type ViewerLanguage } from '../lib/viewerLanguage'
import { callOrToast } from '../lib/calls'
import { formatResponse, responseParser } from '../lib/responseFormat'
import { useIndent } from './useIndent'

// The raw reader's "format" toggle: a pretty-printed copy of the body, dropped when the body changes.
export function useBodyFormatting(opts: {
  record: () => RecordView
  raw: () => boolean
  language: () => ViewerLanguage
}) {
  const { indent } = useIndent()
  const parser = computed(() => responseParser(opts.record().contentType, opts.language()))
  const canFormat = computed(() => opts.raw() && !!parser.value && !!opts.record().responseBody.trim())
  const formattedBody = ref<string | null>(null)
  const formatting = ref(false)
  // Answers to an older toggle are dropped once the body or the toggle has moved on.
  let request = 0
  const displayedBody = computed(() => {
    const body = opts.raw() ? formattedBody.value ?? opts.record().responseBody : opts.record().responseBody
    return opts.language() === 'json' ? unescapeJsonUnicode(body) : body
  })

  async function toggle() {
    const selectedParser = parser.value
    if (!selectedParser || formatting.value) return
    if (formattedBody.value !== null) {
      formattedBody.value = null
      return
    }
    const asked = ++request
    formatting.value = true
    const text = await callOrToast(
      formatResponse(opts.record().responseBody, selectedParser, indent.value),
      'response.raw.formatFailed'
    )
    if (asked !== request) return
    formatting.value = false
    if (text !== undefined) formattedBody.value = text
  }

  function reset() {
    request++
    formattedBody.value = null
    formatting.value = false
  }

  return { canFormat, formattedBody, formatting, displayedBody, toggle, reset }
}
