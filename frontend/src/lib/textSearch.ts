export interface Match {
  from: number
  to: number
}

/** Every place a text holds the query, in any case. A regular expression ignores case without
 *  changing the length of the text, as lowering it can. */
export function findAll(text: string, query: string): Match[] {
  if (!query) return []
  const pattern = new RegExp(query.replace(/[\\^$.*+?()[\]{}|/]/g, '\\$&'), 'giu')
  return Array.from(text.matchAll(pattern), ({ index, 0: { length } }) => ({ from: index, to: index + length }))
}
