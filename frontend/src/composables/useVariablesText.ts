import { useDebounceFn } from '@vueuse/core'
import { VariableKind, type Row, type Variable } from '../../bindings/schemo/internal/domain'
import { SECRET_MASK } from '../lib/layout'
import { isVariableName } from '../lib/vars'
import { t } from '../i18n'
import { FLUSH_MS } from './useDeferredWrite'

const MASK_DOT = SECRET_MASK[0]

/** A set of variables edited as text and saved a pause after the last change. A secret stands in the
 *  text as dots; whatever happens to its line, the dots themselves are never saved as a value. */
export function useVariablesText(opts: {
  scope: () => string | null
  vars: (scope: string | null) => Variable[]
  shown: (variable: Variable) => string
  save: (scope: string | null, vars: Variable[]) => Promise<unknown>
  readSecret: (id: string) => Promise<string>
  refuse: (reason: string) => void
  accept: () => void
  attempt: (call: () => Promise<unknown>) => Promise<boolean>
}) {
  const isSecret = (variable: Variable) => variable.kind === VariableKind.VariableSecret

  // Secrets whose lines were cut. Their values are gone from Go once that is saved, so they are kept
  // here for the line to be pasted back: cut and paste is how lines of a text are reordered.
  let cut = new Map<string, Variable>()
  // A line pasted back is a new row to the editor. It keeps standing for its secret when renamed.
  let pasted = new Map<string, string>()
  let pending: { scope: string | null; vars: Variable[] } | null = null
  let writing: Promise<unknown> | null = null

  const isHidden = (one: Variable) => isSecret(one) && opts.shown(one) === SECRET_MASK

  // The variable a line stands for: the row it was, or the one of its name. Dots can only stand for a
  // hidden value, so they pick that one of the two.
  function heldBy(row: Row, taken: ReadonlySet<string>): Variable | undefined {
    const known = [...opts.vars(opts.scope()), ...cut.values()]
    const id = pasted.get(row.id) ?? row.id
    const name = row.name.trim()
    const same = [
      known.find((one) => one.id === id),
      known.find((one) => one.name === name && !taken.has(one.id)),
    ].filter((one) => one !== undefined)
    const held = (row.value === SECRET_MASK && same.find(isHidden)) || same[0]
    if (held && held.id !== row.id) pasted.set(row.id, held.id)
    return held
  }

  function read(rows: Row[]): Variable[] | null {
    const names = new Set<string>()
    const taken = new Set(rows.map((row) => pasted.get(row.id) ?? row.id))
    const out: Variable[] = []
    for (const row of rows) {
      const name = row.name.trim()
      if (!isVariableName(name)) return refuse(t('environments.nameInvalidLine', { name }))
      if (names.has(name)) return refuse(t('environments.nameRepeated', { name }))
      names.add(name)

      const held = heldBy(row, taken)
      const secret = !!held && isSecret(held)
      const hidden = !!held && isHidden(held)
      const kept = hidden && row.value === SECRET_MASK
      // Dots left over from erasing a hidden value, or on a line that hides none, are no value.
      const dots = hidden ? row.value.includes(MASK_DOT) : row.value.includes(SECRET_MASK) && row.value !== held?.value
      if (dots && !kept) return refuse(t('environments.valueMaskedLine', { name }))
      const id = held?.id ?? row.id
      taken.add(id)
      out.push({
        id,
        name,
        kind: secret ? VariableKind.VariableSecret : VariableKind.VariableText,
        value: kept ? '' : row.value,
        hasValue: kept,
        enabled: row.enabled,
        position: out.length,
      })
    }
    return out
  }

  function refuse(reason: string): null {
    opts.refuse(reason)
    return null
  }

  async function write(scope: string | null, vars: Variable[], values: Map<string, Variable>, leaving: boolean) {
    const left = new Set(vars.map((one) => one.id))
    const gone = opts.vars(scope).filter((one) => !left.has(one.id) && isSecret(one) && one.hasValue)
    // Leaving the set needs no cut line back, so nothing is read for it.
    if (!leaving) for (const one of gone) values.set(one.id, { ...one, value: await opts.readSecret(one.id) })
    const stored = new Set(opts.vars(scope).map((one) => one.id))
    await opts.save(scope, vars.map((one) =>
      one.hasValue && !stored.has(one.id) ? { ...one, value: values.get(one.id)?.value ?? '', hasValue: false } : one
    ))
  }

  // Saves go out one after another, so an older list never lands over a newer one.
  function flush(leaving = false) {
    const next = pending
    pending = null
    if (!next) return
    const values = cut
    const run = () => opts.attempt(() => write(next.scope, next.vars, values, leaving))
    const mine = writing ? writing.then(run) : run()
    writing = mine
    void mine.finally(() => {
      if (writing === mine) writing = null
    })
  }

  const saveSoon = useDebounceFn(() => flush(), FLUSH_MS)

  function apply(rows: Row[]) {
    const vars = read(rows)
    if (!vars) return
    opts.accept()
    pending = { scope: opts.scope(), vars }
    void saveSoon()
  }

  /** Writes what is owed and forgets the lines: another set comes on screen, or none. */
  function leave() {
    flush(true)
    cut = new Map()
    pasted = new Map()
  }

  return { apply, leave }
}
