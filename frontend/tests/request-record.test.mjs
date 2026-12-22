import assert from 'node:assert/strict'
import { test } from 'node:test'
import { h } from 'vue'
import { draw } from './dom.mjs'
import { clientComponent, vite } from './vite.mjs'

const load = await vite({}, {
  other(path) {
    if (/\/(FailureNotice|ResponseBar)\.vue$/.test(path)) return clientComponent(path)
    if (path.endsWith('.vue')) return 'export default {render() {return null}}'
  },
})
const { durationLabel, hasAnswer, hasGrpcStatus, isRecordError, recordFailure } = await load('/src/lib/requestRecord.ts')
const { default: FailureNotice } = await load('/src/components/response/FailureNotice.vue')
const { default: ResponseBar } = await load('/src/components/response/ResponseBar.vue')

const refused = {
  status: 0, durationUs: 40, error: 'dial tcp 127.0.0.1:1: refused', responseBody: '',
  failure: { code: 'connectionRefused', args: { host: '127.0.0.1:1' } },
}

test('a failure says what happened, with the raw text as details', (context) => {
  assert.match(recordFailure(refused).text, /127\.0\.0\.1:1/)
  assert.equal(recordFailure(refused).details, refused.error)
  const view = draw(context, { render: () => h(FailureNotice, { record: refused }) })
  assert.match(view.textOf(), /Connection refused: 127\.0\.0\.1:1/)
  assert.equal(view.withClass('failure-text')[0].props.title, refused.error)
})

test('a general failure and a record from before the codes keep the raw error as details', () => {
  assert.deepEqual(recordFailure({ error: 'odd', failure: { code: 'requestFailed' } }), { text: 'Request failed', details: 'odd' })
  assert.deepEqual(recordFailure({ error: 'old' }), { text: 'Request failed', details: 'old' })
  assert.equal(recordFailure({}), null)
})

test('a failure without a host or a content type still reads well', () => {
  assert.match(recordFailure({ failure: { code: 'timedOut', args: { seconds: '30' } } }).text, /^No answer in 30 s: the server$/)
  assert.match(recordFailure({ failure: { code: 'notEventStream', args: { host: 'a.test' } } }).text, /no content type/)
  assert.match(recordFailure({ failure: { code: 'unknownVariable', args: { variable: 'a, b', count: '2' } } }).text, /^No value: a, b$/)
})

test('without an answer no status, time or size is drawn; a late failure keeps its status', (context) => {
  assert.equal(hasAnswer(refused), false)
  assert.equal(durationLabel(refused), '—')
  assert.equal(isRecordError({ status: 0, failure: refused.failure }), true)
  const bar = (record) => draw(context, { render: () => h(ResponseBar, { record, searchable: false }) })
  assert.equal(bar(refused).textOf(), '')
  assert.match(bar({ ...refused, durationUs: 30_000_000 }).textOf(), /^30,000 ms$/)
  assert.match(bar({ ...refused, status: 200, responseBytes: 5 }).textOf(), /200.*5 B/)
})

test('a gRPC result of 0 is OK only when the call was answered', () => {
  assert.equal(hasGrpcStatus({ status: 0 }, 'grpc'), true)
  assert.equal(hasGrpcStatus({ status: 0, failure: refused.failure }, 'grpc'), false)
  assert.equal(hasGrpcStatus({ status: 14, error: 'x' }, 'grpc'), true)
  assert.equal(hasGrpcStatus({ status: 0 }, ''), false)
})
