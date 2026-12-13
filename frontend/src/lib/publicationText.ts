import type { Collection, PageItem } from '../../bindings/schemo/internal/domain'
import type { Problem } from '../../bindings/schemo/internal/cloud'
import { daysAgo, formatClock, formatDate, t, te, currentLocale, type MessageKey } from '../i18n'
import { findCollection } from './collectionTree'
import { PASSWORD } from './layout'
import type { Visibility } from '../stores/publications'

/** Words a problem with the request name the page could not carry. */
export function problemText(problem: Problem): string {
  const key = `errors.codes.${problem.code}`
  if (!te(key)) return ''
  const args: Record<string, unknown> = { ...(problem.args ?? {}), name: problem.name }
  // A count names the part of the collection it counted, and the word for it is the catalogue's.
  const what = args.what
  if (typeof what === 'string') {
    const part = `errors.parts.${what}`
    args.what = te(part) ? t(part) : what
  }
  return t(key, args)
}

/** The three accesses a page may have, with the line that says what each one means. */
export function visibilityOptions(): { value: Visibility; label: string; hint: string }[] {
  return [
    {
      value: 'unlisted',
      label: t('publications.visUnlisted'),
      hint: t('publications.visUnlistedHint'),
    },
    {
      value: 'public',
      label: t('publications.visPublic'),
      hint: t('publications.visPublicHint'),
    },
    {
      value: 'password',
      label: t('publications.visPassword'),
      hint: t('publications.visPasswordHint'),
    },
  ]
}

/** The word for an access, as the rail and the page draw it. Anything this window does not know reads as unlisted. */
export function visibilityLabel(held: string | undefined): string {
  return (visibilityOptions().find((option) => option.value === held) ?? visibilityOptions()[0]).label
}

/** What a page is called: its collection's name, or the slug it went out under once the collection is gone. */
export function pageName(tree: Collection[], collectionId: string, slug?: string): string {
  return findCollection(tree, collectionId)?.name || slug || ''
}

/** A page's address as it is read out, without the scheme. */
export function pageAddress(url: string): string {
  return url.replace(/^https?:\/\//, '')
}

/** Whether the text a server answered with is one of the accesses this window draws. */
export function isVisibility(held: string | undefined): held is Visibility {
  return held === 'unlisted' || held === 'public' || held === 'password'
}

/** When something happened to a page: today or yesterday with the time, an earlier day by its date. */
export function momentText(ms: number): string {
  if (!ms) return ''
  const days = daysAgo(ms)
  if (days === 0) return t('time.todayAt', { time: formatClock(ms) })
  if (days === 1) return t('time.yesterdayAt', { time: formatClock(ms) })
  const year = new Date(ms).getFullYear() === new Date().getFullYear() ? undefined : 'numeric'
  return formatDate(ms, { day: 'numeric', month: 'long', year })
}

/** Whether a password is one a page may stand behind: the same two numbers Go holds it to. */
export function passwordFits(password: string): boolean {
  return password.length >= PASSWORD.min && password.length <= PASSWORD.max
}

/** Localized labels and colors for the changes identified by Go. */
const CHANGE_SIGNS: Record<string, { glyph: string; tone: string; word: MessageKey }> =
  {
    '+': {
      glyph: '+',
      tone: 'add',
      word: 'publications.changeNew',
    },
    '~': {
      glyph: '~',
      tone: 'edit',
      word: 'publications.changeEdited',
    },
    '-': {
      glyph: '−',
      tone: 'gone',
      word: 'publications.changeGone',
    },
  }

/** One request a page is missing, in the sign, the tone and the words of the row that draws it. */
export interface ChangeNote {
  sign: string
  tone: string
  method: string
  name: string
  what: string
  /** The change as a sentence, for a row with room for one. */
  detail: string
}

/** What a page is missing, row by row. A sign this window has no word for is drawn as it came. */
export function changeNotes(items: PageItem[]): ChangeNote[] {
  return items.map((item) => {
    const held = CHANGE_SIGNS[item.sign]
    const what = changeText(item)
    return {
      sign: held?.glyph ?? item.sign,
      tone: held?.tone ?? '',
      method: item.method,
      name: item.name,
      what,
      detail: changeDetail(item, what),
    }
  })
}

function changeDetail(item: PageItem, what: string): string {
  if (!item.method) return what
  if (item.sign === '+') return t('publications.newDetail')
  if (item.sign === '-') return t('publications.goneDetail')
  return item.fields?.length ? t('publications.editDetail', { what }) : what
}

function changeText(item: PageItem): string {
  const fields = item.fields ?? []
  const restored = fields.find(field => field.startsWith('restored:'))
  if (restored) return t('publications.restoredFrom', { n: Number(restored.slice(9)) })
  const initial = fields.find(field => field.startsWith('initial:'))
  if (initial) return t('publications.changeInitial', { n: Number(initial.slice(8)) })
  if (item.sign !== '~') {
    if (!item.method) return t(item.sign === '+' ? 'publications.changeSectionNew' : 'publications.changeSectionGone')
    const sign = CHANGE_SIGNS[item.sign]
    return sign ? t(sign.word) : ''
  }
  const labels = fields.map(field => {
    const [kind, value, ...name] = field.split(':')
    if (kind === 'parameter') return t('publications.changeParameter', { location: value, name: name.join(':') })
    if (kind === 'response') return t('publications.changeResponse', { status: value, name: name.join(':') }).trim()
    const key = `publications.changeFields.${field}`
    return te(key) ? t(key) : t('publications.changeEdited')
  })
  return labels.length ? new Intl.ListFormat(currentLocale(), { style: 'long', type: 'conjunction' }).format(labels) : t('publications.changeEdited')
}
