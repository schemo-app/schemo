import assert from 'node:assert/strict'
import { test } from 'node:test'
import { vite } from './vite.mjs'

const load = await vite()
const { askedWidth, carryTo, fitWidths, freezeWidths, settleOffset } = await load('/src/lib/tabWidths.ts')

const sum = (values) => values.reduce((total, value) => total + value, 0)
// Where a tab's right edge stands in a row laid out at the given widths.
const rightEdge = (ids, widthOf, id) => sum(ids.slice(0, ids.indexOf(id) + 1).map(widthOf))

test('a tab asks for its mark, its title and the chrome around them', () => {
  assert.equal(askedWidth(16, 50), 67 + 16 + 50)
  assert.equal(askedWidth(22.2, 37), 126)
  // The chrome grows with the interface size; measured text comes in at its own size.
  assert.equal(askedWidth(18, 56, 1.125), Math.round(67 * 1.125 + 18 + 56))
})

test('tabs that fit keep what they ask and fade nothing', () => {
  assert.deepEqual(fitWidths([133, 160, 97], 400), { widths: [133, 160, 97], cut: [false, false, false] })
})

test('a long title stops at the cap and fades there', () => {
  assert.deepEqual(fitWidths([583, 133], 1000), { widths: [240, 133], cut: [true, false] })
  assert.deepEqual(fitWidths([583], 1000, 1.125).widths, [270])
})

test('a short row shrinks every tab by the same factor', () => {
  assert.deepEqual(fitWidths([220, 200, 200], 310), { widths: [110, 100, 100], cut: [true, true, true] })
})

test('no tab shrinks below what it is owed, and what it keeps comes out of the others', () => {
  const fit = fitWidths([240, 240, 240, 83], 443)
  assert.deepEqual(fit.widths, [120, 120, 120, 83])
  assert.ok(sum(fit.widths) <= 443)
  assert.deepEqual(fitWidths([240, 100, 90], 230).widths, [96, 96, 90])
  // Past the point where what is owed overruns the room, every tab stands at that.
  assert.deepEqual(fitWidths([100, 100], 100).widths, [96, 96])
})

test('a held width stands as it is and fades only when short of what its tab asks', () => {
  const fit = fitWidths([200, 100, 100], 300, 1, [undefined, 150, 90])
  assert.deepEqual(fit, { widths: [108, 150, 90], cut: [true, false, true] })
})

test('closing a tab hands its room to the right neighbour, whose close button lands under the pointer', () => {
  const ids = ['a', 'b', 'c', 'd']
  const widths = [100, 150, 120, 90]
  const plan = freezeWidths(ids, widths, 'b')
  assert.deepEqual(plan, { held: { a: 100, c: 150, d: 90 }, next: 'c' })
  const before = rightEdge(ids, (id) => widths[ids.indexOf(id)], 'b')
  assert.equal(rightEdge(['a', 'c', 'd'], (id) => plan.held[id], 'c'), before)
})

test('closing the last tab stretches its left neighbour over it', () => {
  const ids = ['a', 'b', 'c', 'd']
  const widths = [100, 150, 120, 90]
  const plan = freezeWidths(ids, widths, 'd')
  assert.deepEqual(plan, { held: { a: 100, b: 150, c: 210 }, next: 'c' })
  assert.equal(rightEdge(['a', 'b', 'c'], (id) => plan.held[id], 'c'), sum(widths))
})

test('a lone tab hands its room to nobody, and a tab outside the row holds nothing', () => {
  assert.deepEqual(freezeWidths(['a'], [100], 'a'), { held: {}, next: '' })
  assert.equal(freezeWidths(['a', 'b'], [100, 100], 'z'), null)
})

test("a carried tab passes a neighbour once its leading edge crosses the neighbour's middle", () => {
  const widths = [100, 200, 100]
  assert.deepEqual(carryTo(widths, 0, 99), { dx: 99, target: 0 })
  assert.deepEqual(carryTo(widths, 0, 101), { dx: 101, target: 1 })
  assert.deepEqual(carryTo(widths, 2, -49), { dx: -49, target: 2 })
  assert.deepEqual(carryTo(widths, 2, -101), { dx: -101, target: 1 })
})

test('the carry stays inside the row and still reaches either end past a narrower tab', () => {
  assert.deepEqual(carryTo([200, 100], 0, 500), { dx: 100, target: 1 })
  assert.deepEqual(carryTo([100, 200], 1, -500), { dx: -100, target: 0 })
  assert.deepEqual(carryTo([100, 100, 100], 0, 1000), { dx: 200, target: 2 })
})

test('a dropped tab settles in from where it was let go', () => {
  const widths = [100, 200, 100]
  assert.equal(settleOffset(widths, 0, 2, 300), 0)
  assert.equal(settleOffset(widths, 0, 1, 120), -80)
  assert.equal(settleOffset(widths, 2, 0, -250), 50)
  assert.equal(settleOffset(widths, 1, 1, 30), 30)
})
