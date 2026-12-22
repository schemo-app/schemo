import assert from 'node:assert/strict'
import { test } from 'node:test'
import { effectScope, nextTick, ref } from 'vue'
import { vite } from './vite.mjs'

globalThis.window = new EventTarget()
globalThis.document = { body: { style: {} } }
const load = await vite()
const { useTabRow } = await load('/src/composables/useTabRow.ts')

// Outside a browser text is guessed at 7.4px a character: "Tab 1" under GET asks for 126px, gap included.
function rowOf(count, { pins = 0, title = (i) => `Tab ${i}`, width: strip } = {}) {
  const tabs = ref(Array.from({ length: count }, (_, i) => ({ id: String(i), compact: i < pins, title: title(i), method: 'GET' })))
  const active = ref(String(count - 1))
  const moves = []
  const scope = effectScope()
  const row = scope.run(() => useTabRow({
    tabs: () => tabs.value,
    activeId: () => active.value,
    strip: ref(strip ? { clientWidth: strip } : null),
    move: async (id, onto) => moves.push([id, onto]),
  }))
  return { tabs, active, row, moves, width: (id) => row.slotOf(id)?.width, stop: () => scope.stop() }
}

const pointer = (type, fields) => window.dispatchEvent(Object.assign(new Event(type), fields))
const settled = async () => {
  for (let i = 0; i < 5; i++) await Promise.resolve()
}

test('tabs that fit take what their content asks, and no title fades', () => {
  const { row, width, stop } = rowOf(3, { title: (i) => ['Users', 'X', 'Orders by customer'][i] })
  assert.equal(width('0'), 124)
  assert.equal(width('1'), 95)
  assert.equal(width('2'), 220)
  assert.equal(row.hiddenCount.value, 0)
  assert.ok(['0', '1', '2'].every((id) => !row.slotOf(id).cut))
  stop()
})

test('a long title stops at the cap and fades', () => {
  const { row, width, stop } = rowOf(1, { title: () => 'A very long request name that does not fit' })
  assert.equal(width('0'), 238)
  assert.equal(row.slotOf('0').cut, true)
  stop()
})

test('a row short of room shrinks every tab alike and fades their titles', () => {
  const { row, width, stop } = rowOf(7, { title: (i) => `A long request name number ${i} here` })
  const ids = ['0', '1', '2', '3', '4', '5', '6']
  assert.equal(row.hiddenCount.value, 0)
  assert.ok(ids.every((id) => width(id) === width('0') && width(id) < 238))
  assert.ok(ids.reduce((total, id) => total + width(id) + 2, 0) <= 850)
  assert.ok(ids.every((id) => row.slotOf(id).cut))
  stop()
})

test('a short name is not shrunk away when long neighbours fill the row', () => {
  const { row, width, stop } = rowOf(6, { title: (i) => i === 0 ? '/lost' : `A long request name number ${i} here` })
  assert.equal(row.hiddenCount.value, 0)
  assert.ok(width('0') >= 94)
  assert.ok(width('1') > width('0'))
  stop()
})

test('overflow preserves readable titles and keeps the active tab visible', () => {
  const { row, stop } = rowOf(100)
  assert.ok(row.hiddenCount.value > 0)
  assert.ok(row.visibleIds.value.has('99'))
  assert.equal(row.visibleIds.value.size + row.hiddenCount.value, 100)
  for (const id of row.visibleIds.value) assert.ok(row.slotOf(id).width >= 90)
  stop()
})

test('the narrowest window has room for more than one tab, crowded or not', () => {
  for (const count of [2, 9]) {
    const { row, stop } = rowOf(count, { title: (i) => `/v1/customers/${i}/orders`, width: 240 })
    assert.ok(row.visibleIds.value.size > 1, `${count} tabs show ${row.visibleIds.value.size}`)
    assert.equal(row.visibleIds.value.size + row.hiddenCount.value, count)
    stop()
  }
})

test('switching to a hidden tab retains recently used tabs without exceeding capacity', async () => {
  const { active, row, stop } = rowOf(20)
  const capacity = row.visibleIds.value.size
  active.value = '18'
  await nextTick()
  assert.ok(row.visibleIds.value.has('18'))
  assert.ok(row.visibleIds.value.has('19'))
  assert.equal(row.visibleIds.value.size, capacity)
  stop()
})

test('compact collection tabs remain visible and reserve room before overflow is calculated', () => {
  const { row, stop } = rowOf(20, { pins: 3 })
  assert.ok(['0', '1', '2', '19'].every((id) => row.visibleIds.value.has(id)))
  assert.equal(row.visibleIds.value.size + row.hiddenCount.value, 20)
  assert.equal(row.slotOf('0'), undefined)
  for (const id of row.visibleIds.value) if (Number(id) >= 3) assert.ok(row.slotOf(id).width >= 90)
  stop()
})

test('no tabs take no room', () => {
  const { row, stop } = rowOf(0)
  assert.equal(row.visibleIds.value.size, 0)
  assert.equal(row.hiddenCount.value, 0)
  stop()
})

test('closing a tab hands its width to the next one until the pointer leaves the strip', () => {
  const { tabs, row, width, stop } = rowOf(4, { title: (i) => ['Users', 'Orders by customer', 'X', 'Tab'][i] })
  const before = ['0', '1', '2', '3'].map(width)
  const hold = row.freeze('1')
  tabs.value = tabs.value.filter((tab) => tab.id !== '1')
  assert.equal(hold(), '2')
  assert.deepEqual(['0', '2', '3'].map(width), [before[0], before[1], before[3]])
  row.release()
  assert.equal(width('2'), before[2])
  stop()
})

test('closing the last tab stretches the one before it, and a new tab ends the hold', async () => {
  const { tabs, row, width, stop } = rowOf(3)
  const before = ['0', '1', '2'].map(width)
  const hold = row.freeze('2')
  tabs.value = tabs.value.slice(0, 2)
  assert.equal(hold(), '1')
  assert.equal(width('1'), before[1] + 2 + before[2])
  tabs.value = [...tabs.value, { id: '9', compact: false, title: 'Tab 9', method: 'GET' }]
  await nextTick()
  assert.equal(width('1'), before[1])
  stop()
})

test('a tab carried past a wider neighbour lands in its place and settles in', async () => {
  const { row, moves, stop } = rowOf(3, { title: (i) => ['A', 'Orders by customer', 'B'][i] })
  row.press({ button: 0, clientX: 100 }, '0')
  pointer('pointermove', { clientX: 103 })
  assert.equal(row.carried.value, '')
  pointer('pointermove', { clientX: 220 })
  assert.equal(row.carried.value, '0')
  assert.deepEqual(['0', '1', '2'].map((id) => row.offsetOf(id)), [120, -97, 0])
  assert.equal(document.body.style.userSelect, 'none')
  pointer('pointerup', { clientX: 220 })
  await settled()
  assert.deepEqual(moves, [['0', '1']])
  assert.equal(row.carried.value, '')
  assert.equal(row.settling.value, '0')
  assert.equal(row.offsetOf('0'), 120 - 222)
  assert.equal(document.body.style.userSelect, '')
  stop()
})

test('a carry given up with Escape leaves the order as it was', async () => {
  const { row, moves, stop } = rowOf(3)
  row.press({ button: 0, clientX: 300 }, '2')
  pointer('pointermove', { clientX: 150 })
  assert.equal(row.carried.value, '2')
  pointer('keydown', { key: 'Escape' })
  pointer('pointerup', { clientX: 150 })
  await settled()
  assert.equal(row.carried.value, '')
  assert.deepEqual(moves, [])
  assert.equal(document.body.style.userSelect, '')
  stop()
})
