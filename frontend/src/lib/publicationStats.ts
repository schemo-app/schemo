import { ActivityPeriod, type PublicationVersion } from '../../bindings/schemo/internal/domain'
import { t, type MessageKey } from '../i18n'
import { momentText } from './publicationText'

/** The periods the views chart switches between, in the order the switch draws them. */
export const PERIODS: readonly { value: ActivityPeriod; label: MessageKey }[] = [
  { value: ActivityPeriod.ActivityWeek, label: 'publications.periodPick.week' },
  { value: ActivityPeriod.ActivityMonth, label: 'publications.periodPick.month' },
  { value: ActivityPeriod.ActivityYear, label: 'publications.periodPick.year' },
]

// A day a bar for a week or a month, a month a bar for a year.
const BARS: Record<string, number> = { week: 7, month: 30, year: 12 }

export interface Bar {
  height: string
  current: boolean
  title: string
}

/** The chart's bars: each as tall as its share of the busiest, never flat, today's last. A series the
 *  server did not send draws as a period nobody read. */
export function barsOf(series: readonly number[] | null | undefined, period: ActivityPeriod): Bar[] {
  const count = BARS[period] ?? BARS.month
  const held = series ?? []
  const values = Array.from({ length: count }, (_, at) => held[held.length - count + at] ?? 0)
  const most = Math.max(1, ...values)
  const unit = period === ActivityPeriod.ActivityYear ? 'publications.viewsPerMonth' : 'publications.viewsPerDay'
  return values.map((value, at) => ({
    height: `${Math.max(4, Math.round((value / most) * 100))}%`,
    current: at === count - 1,
    title: t(unit, { views: t('publications.views', value) }),
  }))
}

export interface PageEvent {
  when: string
  text: string
  note: string
}

// The summary lists the latest versions; the versions tab has all of them.
const EVENTS_SHOWN = 5

/** What happened to a page, newest first: its versions, and after the newest how often it was taken
 *  into an application over the last thirty days. */
export function eventsOf(versions: readonly PublicationVersion[] | null | undefined, imports: number): PageEvent[] {
  const events: PageEvent[] = []
  for (const [at, version] of (versions ?? []).slice(0, EVENTS_SHOWN).entries()) {
    events.push({
      when: momentText(version.publishedAt),
      text: version.revision === 1 ? t('publications.firstPublication') : t('publications.publishedVersion', { n: version.revision }),
      note: versionNote(version),
    })
    if (at === 0 && imports > 0) {
      events.push({ when: t('publications.last30Days'), text: t('publications.imported'), note: t('publications.importedTimes', imports) })
    }
  }
  return events
}

/** What a version carried: the version it restored, or its requests and environment. */
export function versionNote(version: PublicationVersion): string {
  if (version.restoredFrom) return t('publications.restoredFrom', { n: version.restoredFrom })
  return [t('publications.versionRequests', version.requests), version.environmentName].filter(Boolean).join(' · ')
}
