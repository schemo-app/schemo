import assert from 'node:assert/strict'
import { test } from 'node:test'
import { vite } from './vite.mjs'

const load = await vite({
  '/src/i18n/index.ts': `export const t = (key, args) => args === undefined ? key : key + ' ' + JSON.stringify(args)`,
  '/bindings/schemo/internal/domain/index.ts':
    `export const ProxyMode = {ProxyManual:'manual', ProxySystem:'system', ProxyOff:'off'};`,
})
const { proxyActive, proxyAddress, proxyBarText, proxyHealth, proxyProbeText } = await load('/src/lib/proxyStatus.ts')

const proxy = fields => ({
  mode: 'system', protocol: 'http', host: '', port: 0, defaultPort: 3128,
  user: '', hasPassword: false, bypass: [], ...fields,
})

test('a custom proxy is shown at the address it is dialled on, a blank port read as the default', () => {
  assert.equal(proxyAddress(proxy({ mode: 'manual', host: 'proxy.local', port: 8888 })), 'proxy.local:8888')
  assert.equal(proxyAddress(proxy({ mode: 'manual', host: 'proxy.local' })), 'proxy.local:3128')
  assert.equal(proxyAddress(proxy({ mode: 'manual', host: '::1', port: 8080 })), '[::1]:8080')
  assert.equal(proxyAddress(proxy({ mode: 'manual' })), '')
})

test('the status bar names each mode, and a custom proxy by its address', () => {
  assert.equal(proxyBarText(proxy({ mode: 'off' })), 'status.proxyOff')
  assert.equal(proxyBarText(proxy({ mode: 'system' })), 'status.proxySystem')
  assert.equal(
    proxyBarText(proxy({ mode: 'manual', host: '127.0.0.1', port: 8888 })),
    'status.proxyAddress {"address":"127.0.0.1:8888"}'
  )
  assert.equal(proxyBarText(proxy({ mode: 'manual' })), 'status.proxyCustom')
})

test('the dot lights only while requests go through a proxy', () => {
  assert.equal(proxyActive(proxy({ mode: 'off', host: 'proxy.local' })), false)
  assert.equal(proxyActive(proxy({ mode: 'system' })), true)
  assert.equal(proxyActive(proxy({ mode: 'manual', host: 'proxy.local' })), true)
  assert.equal(proxyActive(proxy({ mode: 'manual' })), false)
})

test('the dot is green while the proxy answers, red when it cannot be reached or let in, grey when direct', () => {
  const custom = proxy({ mode: 'manual', host: 'proxy.local' })
  assert.equal(proxyHealth(custom, null), 'idle')
  assert.equal(proxyHealth(custom, { ok: true, millis: 12, status: 200 }), 'ok')
  // A proxy that serves only internal hosts refuses the test's own one, and is reached all the same.
  assert.equal(proxyHealth(custom, { ok: false, millis: 30, status: 403 }), 'ok')
  assert.equal(proxyHealth(custom, { ok: false, millis: 0, status: 407, needsAuth: true }), 'fail')
  assert.equal(proxyHealth(custom, { ok: false, millis: 0, status: 0, needsTls: true }), 'fail')
  assert.equal(proxyHealth(custom, { ok: false, millis: 0, status: 0, error: 'connection refused' }), 'fail')
  // A system mode with nothing in the environment answers with an empty probe: requests go direct.
  assert.equal(proxyHealth(proxy({ mode: 'system' }), { ok: false, millis: 0, status: 0 }), 'idle')
  assert.equal(proxyHealth(proxy({ mode: 'off' }), { ok: true, millis: 1, status: 200 }), 'idle')
})

test('the test answer reads the same on the status bar as in the settings pane', () => {
  assert.equal(proxyProbeText({ ok: true, millis: 12, status: 200 }, ''), 'settings.proxy.probeOk {"ms":"12"}')
  assert.equal(proxyProbeText({ ok: false, millis: 0, status: 407, needsAuth: true }, ''), 'settings.proxy.probeAuth')
  assert.equal(proxyProbeText({ ok: false, millis: 0, status: 0, needsTls: true }, ''), 'settings.proxy.probeTls')
  assert.equal(proxyProbeText({ ok: false, millis: 0, status: 0, error: 'connection refused' }, ''), 'connection refused')
  assert.equal(
    proxyProbeText({ ok: false, millis: 0, status: 403 }, ''),
    'settings.proxy.probeRefused {"destination":"example.com:443","status":"403"}'
  )
})
