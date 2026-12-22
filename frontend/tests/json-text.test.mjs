import assert from 'node:assert/strict'
import { test } from 'node:test'
import { vite } from './vite.mjs'

const load = await vite()
const { prettyJson, prettyJsonText, unescapeJsonUnicode } = await load('/src/lib/json.ts')

test('an integer past 2^53 keeps the digits it was sent with', () => {
  assert.equal(prettyJsonText('{"ledger":9007199254740993,"n":-12345678901234567890}', 0),
    '{"ledger":9007199254740993,"n":-12345678901234567890}')
})

test('a number is written as it was sent', () => {
  assert.equal(prettyJsonText('{"a":1.50,"b":[1e3,2]}', 0), '{"a":1.50,"b":[1e3,2]}')
})

test('everything else is indented as the parsed value would be', () => {
  const text = '{"a":1.5,"b":[1000,2],"c":"x","a":2}'
  assert.equal(prettyJsonText(text), prettyJson(JSON.parse(text)))
})

test('the tree and the table show, find and sort numbers as they were sent', async () => {
  const { parseExactJson } = await load('/src/lib/jsonNumber.ts')
  const { buildJsonTree, jsonValueView } = await load('/src/lib/jsonTree.ts')
  const { cellText, tableColumns, tableRows } = await load('/src/lib/jsonTable.ts')
  const { value } = parseExactJson('[{"id":9007199254740993,"price":1.10},{"id":5,"price":1.05}]')
  const nodes = buildJsonTree(value)
  const id = nodes.get('$[0].id')
  assert.equal(id.kind, 'number')
  assert.equal(jsonValueView(id, () => '').text, '9007199254740993')
  assert.equal(cellText(value[0].price), '1.10')
  assert.equal(cellText(value[0]), '{"id":9007199254740993,"price":1.10}')
  const array = nodes.get('$')
  const columns = tableColumns(array)
  assert.deepEqual(columns.map(column => column.key), ['id', 'price'])
  const sorted = tableRows(array, columns, [], { column: columns[1], descending: false })
  assert.deepEqual(sorted.map(row => row.path), ['$[1]', '$[0]'])
  assert.equal(parseExactJson('{').ok, false)
})

test('text search ignores case and finds every match', async () => {
  const { findAll } = await load('/src/lib/textSearch.ts')
  assert.deepEqual(findAll('İİ a.b A.B axb', 'a.b'), [{ from: 3, to: 6 }, { from: 7, to: 10 }])
  assert.equal(findAll('x'.repeat(5000), 'X').length, 5000)
  assert.deepEqual(findAll('text', ''), [])
})

test('a text that is not JSON gives nothing', () => {
  assert.equal(prettyJsonText('<catalog/>'), null)
})

test('unicode escapes read as letters while the text stays the same JSON', () => {
  const text = String.raw`{"name":"\u0422\u0435\u0441\u0442 \ud83d\ude00","q":"\u0022\u000a","path":"C:\\u0442"}`
  const shown = unescapeJsonUnicode(text)
  assert.equal(shown, String.raw`{"name":"Тест 😀","q":"\u0022\u000a","path":"C:\\u0442"}`)
  assert.deepEqual(JSON.parse(shown), JSON.parse(text))
})
