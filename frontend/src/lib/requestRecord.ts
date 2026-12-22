import {
  BodySide,
  type BodyRef,
  type CookieWrite,
  type Failure,
  type HeaderPair,
  type Protocol,
  type Record as RequestRecord,
} from '../../bindings/schemo/internal/domain'
import { failureText, formatBytes, formatDay, formatDuration, formatNumber, t } from '../i18n'
import { hasResponseStatus } from './format'
import { splitAddress } from './address'
import { protocolOf, requestLabel } from './protocol'

/** How big a record's answer is, or a dash for one that carried nothing. */
export function responseSize(record: Pick<RequestRecord, 'responseBody'>): string {
  const size = record.responseBody?.size ?? 0
  return size > 0 ? formatBytes(size) : '—'
}

/** Groups adjacent history records by display date, preserving their order. */
export function recordsByDay(records: RequestRecord[]): { day: number; label: string; items: RequestRecord[] }[] {
  const groups: { day: number; label: string; items: RequestRecord[] }[] = []
  for (const record of records) {
    const day = new Date(record.startedAt).setHours(0, 0, 0, 0)
    const last = groups.at(-1)
    if (last?.day === day) {
      last.items.push(record)
    } else {
      groups.push({ day, label: formatDay(record.startedAt), items: [record] })
    }
  }
  return groups
}

export function recordSize(record: RequestRecord): string {
  const stream = protocolOf(record.protocol).stream
  if (stream) return t(stream.count, record.messageCount ?? 0)
  return record.responseBody?.size ? responseSize(record) : ''
}

export function matchesRecord(record: RequestRecord, query: string): boolean {
  return `${requestLabel(record)} ${record.url} ${record.operation ?? ''} ${record.status}`.toLowerCase().includes(query) ||
    (record.agent ?? '').toLowerCase().includes(query)
}

export function isRecordError(record: RequestRecord): boolean {
  if (record.error || record.failure) return true
  if (protocolOf(record.protocol).status === 'grpc') return record.status !== 0
  return record.status >= 400 && record.status < 600
}

const MICROS_PER_SECOND = 1_000_000

/** A request is slow from one second up. */
export function isSlow(record: Pick<RequestRecord, 'durationUs'>): boolean {
  return record.durationUs >= MICROS_PER_SECOND
}

/** What is known of how a request failed; a run's result and a record both carry it. */
export interface FailedRecord {
  error?: string
  failure?: Failure | null
}

type AnsweredRecord = FailedRecord & Pick<RequestRecord, 'status'> &
  Partial<Pick<RequestRecord, 'statusText' | 'protocol' | 'cancelled'>>

/** Whether the server answered at all. Without an answer there is no status, size or body to draw. */
export function hasAnswer(record: AnsweredRecord): boolean {
  if (hasResponseStatus(record.status, record.protocol, record.statusText)) return true
  return !record.error && !record.failure && !record.cancelled
}

/** Whether a run's result has a gRPC status, where 0 is "OK" unless the call never got an answer. */
export function hasGrpcStatus(result: FailedRecord & { status?: number | null }, protocol?: Protocol): boolean {
  if (protocolOf(protocol).status !== 'grpc' || result.status == null) return false
  return result.status !== 0 || !(result.error || result.failure)
}

/** A failure in a few words, with the raw text as details; null for a request that got through. */
export function recordFailure(record: FailedRecord): { text: string; details: string } | null {
  if (!record.error && !record.failure) return null
  return { text: failureText(record.failure) || t('errors.codes.requestFailed'), details: record.error ?? '' }
}

/** A list row's duration: milliseconds, seconds once slow, or a note while still running. */
export function durationLabel(record: AnsweredRecord & Pick<RequestRecord, 'active' | 'durationUs'>): string {
  if (record.active) return t('request.protocol.inProgress')
  // A request refused on the spot took no time worth a number.
  if (!hasAnswer(record) && record.durationUs < 1000) return '—'
  if (!isSlow(record)) return formatDuration(record.durationUs)
  return `${formatNumber(record.durationUs / MICROS_PER_SECOND, 1)} ${t('units.s')}`
}

function recordEntry(record: RequestRecord, scope: string) {
  const { host, path } = splitAddress(record.url)
  const normalizedPath = path.split(/[?#]/, 1)[0]
    .replace(/\/(?:\d+|[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})(?=\/|$)/gi, '/{id}') || '/'
  const origin = record.url.slice(0, record.url.length - path.length)
  const key = JSON.stringify([
    scope, record.senderId, requestLabel(record), origin, normalizedPath, record.operation, record.status, Boolean(record.error), record.active,
  ])
  return { record, host, path, normalizedPath, key }
}

export function repeatedRecordsByDay(
  records: RequestRecord[],
  expandedIds: ReadonlySet<string>,
  scopeOf: (record: RequestRecord) => string = () => '',
) {
  return recordsByDay(records).map(({ day, label, items }) => {
    const repeats: ReturnType<typeof recordEntry>[][] = []
    for (const record of items) {
      const entry = recordEntry(record, scopeOf(record))
      const previous = repeats.at(-1)
      if (previous?.[0].key === entry.key) previous.push(entry)
      else repeats.push([entry])
    }
    const rows = repeats.flatMap(repeat => {
      const first = repeat[0]
      const expanded = expandedIds.has(first.record.id)
      const repeated = repeat.length >= 3
      const entries = () => repeat.map(entry => ({ ...entry, repeatCount: 0, indented: repeated, expanded: false }))
      if (!repeated) return entries()
      const summary = { ...first, path: first.normalizedPath, repeatCount: repeat.length, indented: false, expanded }
      return expanded ? [summary, ...entries()] : [summary]
    })
    return { day, label, count: items.length, rows }
  })
}

/** Flattened view model of a backend record with normalized collections and extracted body content. */
/** One row of a day-grouped history list: a record, or the summary of a run of repeats. */
export type RecordRow = ReturnType<typeof repeatedRecordsByDay>[number]['rows'][number]

export type RecordView = Omit<
    RequestRecord,
    | 'requestBody'
    | 'responseBody'
    | 'requestHeaders'
    | 'responseHeaders'
    | 'cookieWrites'
> & {
  requestHeaders: HeaderPair[]
  responseHeaders: HeaderPair[]
  cookieWrites: CookieWrite[]
  requestBody: string
  responseBody: string
  /** The answer is bytes: Go keeps them, and the window offers to save them instead of reading them. */
  responseBinary: boolean
}

/** A record's bodies as read: the references it came with, filled in where they had to be fetched. */
export interface RecordBodies {
  request?: BodyRef
  response?: BodyRef
}

export function recordView(record: RequestRecord, bodies?: RecordBodies): RecordView {
  return {
    ...record,
    requestHeaders: record.requestHeaders ?? [],
    responseHeaders: record.responseHeaders ?? [],
    cookieWrites: record.cookieWrites ?? [],
    requestBody: (bodies?.request ?? record.requestBody)?.inline ?? '',
    responseBody: (bodies?.response ?? record.responseBody)?.inline ?? '',
    responseBinary: !!(bodies?.response ?? record.responseBody)?.binary,
  }
}

/** Whether a body is too large to have come inline and has to be read on its own. */
export function bodyMissing(ref: BodyRef | null | undefined): boolean {
  return !!ref && ref.size > 0 && !ref.inline && !ref.binary
}

// Go reads the text of an answer in another charset; until then it is only bytes.
const otherCharset = /;\s*charset\s*=\s*"?(?!utf-?8\b|us-ascii\b)[\w-]/i

/** A record's bodies, reading each side it came without; `read` answering undefined keeps the
 *  reference the record carried. */
export async function readMissingBodies(
  record: RequestRecord,
  read: (side: BodySide) => Promise<BodyRef | undefined>
): Promise<RecordBodies> {
  const request = record.requestBody ?? undefined
  const response = record.responseBody ?? undefined
  return {
    request: bodyMissing(request) ? (await read(BodySide.SideRequest)) ?? request : request,
    response: bodyMissing(response) || (response?.size && otherCharset.test(record.contentType ?? '')) ? (await read(BodySide.SideResponse)) ?? response : response,
  }
}
