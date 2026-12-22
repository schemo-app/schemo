import { splitAddress } from './address'

/** What a tab says in a narrow strip. */
export interface TabLabel {
  text: string
  /** An address, whose end tells it from its neighbours: it is cut at the start. */
  address: boolean
  /** The host left out of the text, as other open tabs have it too. */
  host: string
}

// A saved request takes its address for a name until it is given one, so a name may be an address.
const ADDRESS = /^(?:\{\{[^{}]+\}\}|[^\s/?#]*[.:][^\s/?#]*)(?:[/?#]\S*)?$/

/** Tells open tabs apart by their titles: the ones that share a host go by path, and a query is shown
 *  only where the path alone would name two of them. */
export function tabLabels(titles: string[]): TabLabel[] {
  const parts = titles.map((title) => {
    if (!ADDRESS.test(title)) return null
    const { host, path } = splitAddress(title)
    return { host, path: path.replace(/[?#].*$/, ''), full: path }
  })
  const count = (values: (string | undefined)[]) => {
    const seen = new Map<string | undefined, number>()
    for (const value of values) seen.set(value, (seen.get(value) ?? 0) + 1)
    return seen
  }
  const hosts = count(parts.map((part) => part?.host))
  const paths = count(parts.map((part) => part ? part.host + part.path : undefined))

  return titles.map((title, at) => {
    const part = parts[at]
    if (!part) return { text: title, address: false, host: '' }
    const path = paths.get(part.host + part.path)! > 1 ? part.full : part.path
    // The bare host stays a host: a lone slash would say nothing.
    const short = hosts.get(part.host)! > 1 && path.length > 1
    return { text: short ? path : part.host + path, address: true, host: short ? part.host : '' }
  })
}
