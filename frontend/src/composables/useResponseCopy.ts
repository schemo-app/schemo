import { computed } from 'vue'
import type { RecordView } from '../lib/requestRecord'
import { useCopyFeedback } from './useCopyFeedback'
import type { ResponseTab } from '../lib/responseView'

// What the row's copy button copies, reading by reading. Cookies, Timings and Scripts have no
// single text, so the answer there is null and the button is not drawn.
export function useResponseCopy(opts: {
  record: () => RecordView
  tab: () => ResponseTab
  bodyText: () => string
  exportText: (format: string) => string | undefined
}) {
  const { copied, copy } = useCopyFeedback()

  const sentText = computed(() => {
    const record = opts.record()
    return [
      `${record.method} ${record.url}`,
      ...record.requestHeaders.map((requestHeader) => `${requestHeader.name}: ${requestHeader.value}`),
      ...(record.requestBody ? ['', record.requestBody] : []),
    ].join('\n')
  })

  const copyText = computed<string | null>(() => {
    switch (opts.tab()) {
      case 'body':
        return opts.record().responseBinary ? null : opts.bodyText()
      case 'headers':
        return opts
          .record()
          .responseHeaders.map((responseHeader) => `${responseHeader.name}: ${responseHeader.value}`)
          .join('\n')
      case 'request':
        return sentText.value
      default:
        return null
    }
  })

  async function copyExport(format: string) {
    const text = opts.exportText(format)
    if (text) await copy(text)
  }

  return { copied, copy, copyText, copyExport }
}

/** What the search is looking at. */
