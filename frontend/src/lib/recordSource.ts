import { RecordSource, type Record as RequestRecord } from '../../bindings/schemo/internal/domain'
import { t, type MessageKey } from '../i18n'

/** Where a record came from, as the history filters it: sent by hand, captured in a browser, or
 *  sent by an agent over MCP. */
export type RecordOrigin = 'manual' | 'browser' | 'mcp'
export type OriginFilter = 'all' | RecordOrigin

export const ORIGIN_LABELS = {
  all: 'history.filterAll',
  manual: 'history.filterManual',
  browser: 'history.filterBrowser',
  mcp: 'history.filterMcp',
} as const satisfies Record<OriginFilter, MessageKey>

export const ORIGIN_ICONS = { manual: 'MousePointer2', browser: 'Globe', mcp: 'Asterisk' } as const

export function originOf(record: RequestRecord): RecordOrigin {
  if (record.agent) return 'mcp'
  return record.source === RecordSource.SourceBrowser ? 'browser' : 'manual'
}

/** The origin in words: an agent is named, the rest say where they were sent from. */
export function originText(record: RequestRecord): string {
  if (record.agent) return t('history.sourceAgent', { agent: record.agent })
  return t(ORIGIN_LABELS[originOf(record)])
}
