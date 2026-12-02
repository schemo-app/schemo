import { ActivityPeriod, type OpenedRequest, type PublicationVersion } from '../../bindings/schemo/internal/domain'
import { formatNumber, t, type MessageKey } from '../i18n'
import { momentText } from './publicationText'

/** The periods the views chart switches between, in the order the switch draws them. */
export const PERIODS = [ActivityPeriod.ActivityWeek, ActivityPeriod.ActivityMonth, ActivityPeriod.ActivityYear] as const

// A day a bar for a week or a month, a month a bar for a year.
const BARS: Record<string, number> = { week: 7, month: 30, year: 12 }

/** The words a period is drawn with: on its switch, after the chart's title, in the comparison. */
export function periodWords(period: ActivityPeriod): { pick: MessageKey; label: MessageKey; versus: MessageKey } {
  if (period === ActivityPeriod.ActivityWeek) {
    return { pick: 'publications.periodPick.week', label: 'publications.period.week', versus: 'publications.versus.week' }
  }
  if (period === ActivityPeriod.ActivityYear) {
    return { pick: 'publications.periodPick.year', label: 'publications.period.year', versus: 'publications.versus.year' }
  }
  return { pick: 'publications.periodPick.month', label: 'publications.period.month', versus: 'publications.versus.month' }
}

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

export interface Delta {
  text: string
  tone: 'up' | 'down' | 'flat'
}

/** How the period compares with the one before, or nothing when there is no whole period to compare. */
export function deltaOf(views: number, previous: number | null | undefined): Delta | null {
  if (!previous) return null
  const change = Math.round(((views - previous) / previous) * 100)
  if (change > 0) return { text: `+${formatNumber(change)}%`, tone: 'up' }
  if (change < 0) return { text: `−${formatNumber(-change)}%`, tone: 'down' }
  return { text: '0%', tone: 'flat' }
}

/** The three marks under the chart: where it starts, its middle and where it ends. */
export function axisOf(period: ActivityPeriod): [string, string, string] {
  if (period === ActivityPeriod.ActivityWeek) return [t('publications.axis.weekStart'), '', t('publications.axis.today')]
  if (period === ActivityPeriod.ActivityYear) {
    return [t('publications.axis.yearStart'), t('publications.axis.yearMiddle'), t('publications.axis.thisMonth')]
  }
  return [t('publications.axis.monthStart'), t('publications.axis.monthMiddle'), t('publications.axis.today')]
}

/** The most opened requests with each one's share of the first, which is how long its bar is. */
export function topOf(top: readonly OpenedRequest[] | null | undefined): (OpenedRequest & { share: string })[] {
  const held = top ?? []
  const most = Math.max(1, held[0]?.opens ?? 0)
  return held.map(one => ({ ...one, share: `${Math.round((one.opens / most) * 100)}%` }))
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
