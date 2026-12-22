import assert from 'node:assert/strict'
import { test } from 'node:test'
import { reactive } from 'vue'
import { vite } from './vite.mjs'

const workspaces = globalThis.reachWorkspaces = reactive({ state: {}, active: null })
const load = await vite({
  '/src/i18n/index.ts': 'export const t = key => key',
  '/src/stores/workspaces.ts': 'export const useWorkspacesStore = () => globalThis.reachWorkspaces',
})
const { useHistoryReach } = await load('/src/composables/useHistoryReach.ts')

test('deleting history says who else loses it', () => {
  const { reach } = useHistoryReach()
  const show = (workspace) => {
    workspaces.active = { remoteId: 'r', kind: 'personal', access: { write: true }, ...workspace }
    return reach.value
  }
  assert.equal(show({}), 'history.clearsDevices')
  assert.equal(show({ kind: 'team' }), 'history.clearsTeam')
  assert.equal(show({ kind: 'team', access: { write: false } }), '')
  assert.equal(show({ remoteId: '' }), '')
})
