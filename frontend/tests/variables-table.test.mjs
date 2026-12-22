import assert from 'node:assert/strict'
import { test } from 'node:test'
import { h } from 'vue'
import { draw } from './dom.mjs'
import { clientComponent, vite } from './vite.mjs'

// The table and the text editor together, as a person renames in them.
const load = await vite({
  '/src/i18n/index.ts': 'export const t = (key) => key; export const describeFailure = String',
  '/src/stores/environments.ts': 'export const useEnvironmentsStore = () => globalThis.variablesTable',
  '/src/composables/usePlatform.ts': 'export const usePlatform = () => ({ isMac: { value: false }, shortcut: (key) => key })',
  '/src/lib/varPeek.ts': 'export const vVarPeek = {}',
}, {
  other(path) {
    if (/\/(VariablesTable|BulkRowsEditor)\.vue$/.test(path)) return clientComponent(path)
    if (path.endsWith('.vue')) return 'export default { render() { return null } }'
  },
})
const { default: VariablesTable } = await load('/src/components/environments/VariablesTable.vue')

test('renaming secrets as text sends Go the same secrets under their new names', async (context) => {
  const saved = []
  const secret = (id, name) => ({ id, name, kind: 'secret', value: '', hasValue: true, enabled: true, position: 0 })
  const vars = [secret('a', 'ONE'), secret('b', 'TWO')]
  globalThis.variablesTable = {
    sheetFocus: null, revealed: {}, varsOf: () => vars, isRevealed: () => false,
    saveScope: async (_, next) => { saved.push(next) },
  }
  const view = draw(context, { render: () => h(VariablesTable, { envId: 'local', locked: false, textMode: true }) })
  const field = view.withClass('bulk-text')[0]
  const text = field.value ?? field.props.value
  field.props['onUpdate:modelValue'](text.replace('ONE', 'FIRST').replace('TWO', 'SECOND'))
  await new Promise((done) => setTimeout(done, 700))
  assert.deepEqual(saved.at(-1).map((one) => [one.id, one.name, one.kind, one.value, one.hasValue]), [
    ['a', 'FIRST', 'secret', '', true], ['b', 'SECOND', 'secret', '', true],
  ])
})
