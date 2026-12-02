import assert from 'node:assert/strict'
import { test } from 'node:test'
import { vite } from './vite.mjs'

const load = await vite({
  '/src/i18n/index.ts': `export const t = (key, args) => args === undefined ? key : key + ' ' + JSON.stringify(args);
    export const te = () => true; export const currentLocale = () => 'en';
    export const formatNumber = value => String(value); export const formatDate = () => 'on a day';
    export const formatClock = () => '18:40'; export const daysAgo = ms => ms;`,
})
const { visibilityLabel, pageName, momentText } = await load('/src/lib/publicationText.ts')
const { barsOf, deltaOf, axisOf, eventsOf, topOf } = await load('/src/lib/publicationStats.ts')

test('each access is named by the catalogue, and an unknown one reads as unlisted', () => {
  assert.equal(visibilityLabel('public'), 'publications.visPublic')
  assert.equal(visibilityLabel('password'), 'publications.visPassword')
  assert.equal(visibilityLabel('unlisted'), 'publications.visUnlisted')
  assert.equal(visibilityLabel(undefined), 'publications.visUnlisted')
  assert.equal(visibilityLabel('somebody-elses'), 'publications.visUnlisted')
})

test('a page is called by its collection, then by its slug, then by nothing', () => {
  const tree = [{ id: 'outer', name: 'Shop', children: [{ id: 'inner', name: 'Orders', children: [] }] }]
  assert.equal(pageName(tree, 'outer', 'shop-1'), 'Shop')
  assert.equal(pageName(tree, 'inner', 'orders-1'), 'Orders')
  assert.equal(pageName(tree, 'gone', 'shop-1'), 'shop-1')
  assert.equal(pageName(tree, 'gone'), '')
})

test('the chart draws every bar of the period, today last, and none of them flat', () => {
  const month = barsOf([5, 0, 10], 'month')
  assert.equal(month.length, 30)
  assert.deepEqual(month.slice(-3).map(bar => bar.height), ['50%', '4%', '100%'])
  assert.equal(month[0].height, '4%')
  assert.deepEqual(month.map(bar => bar.current).lastIndexOf(true), 29)
  assert.equal(month.filter(bar => bar.current).length, 1)
  assert.equal(barsOf(null, 'week').length, 7)
  const year = barsOf(Array.from({ length: 12 }, (_, at) => at), 'year')
  assert.equal(year.length, 12)
  assert.match(year[11].title, /publications.viewsPerMonth/)
  assert.match(month[29].title, /publications.viewsPerDay/)
})

test('a period is compared only with a period that had views', () => {
  assert.equal(deltaOf(10, null), null)
  assert.equal(deltaOf(10, undefined), null)
  assert.equal(deltaOf(10, 0), null)
  assert.deepEqual(deltaOf(121, 100), { text: '+21%', tone: 'up' })
  assert.deepEqual(deltaOf(95, 100), { text: '−5%', tone: 'down' })
  assert.deepEqual(deltaOf(100, 100), { text: '0%', tone: 'flat' })
})

test('the axis names where each period starts and ends', () => {
  assert.deepEqual(axisOf('week'), ['publications.axis.weekStart', '', 'publications.axis.today'])
  assert.deepEqual(axisOf('month'), ['publications.axis.monthStart', 'publications.axis.monthMiddle', 'publications.axis.today'])
  assert.deepEqual(axisOf('year'), ['publications.axis.yearStart', 'publications.axis.yearMiddle', 'publications.axis.thisMonth'])
})

test('the most opened requests are drawn against the first', () => {
  const top = topOf([{ name: 'a', opens: 8 }, { name: 'b', opens: 2 }])
  assert.deepEqual(top.map(one => one.share), ['100%', '25%'])
  assert.deepEqual(topOf(null), [])
})

test('events list the latest versions, the first named as such, with imports after the newest', () => {
  const version = (revision, extra = {}) => ({ revision, publishedAt: 5, requests: 4, environmentName: 'Production', restoredFrom: 0, ...extra })
  const events = eventsOf([version(3, { restoredFrom: 1 }), version(2), version(1, { environmentName: '' })], 37)
  assert.deepEqual(events.map(event => event.text), [
    'publications.publishedVersion {"n":3}', 'publications.imported', 'publications.publishedVersion {"n":2}', 'publications.firstPublication',
  ])
  assert.equal(events[0].note, 'publications.restoredFrom {"n":1}')
  assert.equal(events[1].when, 'publications.last30Days')
  assert.equal(events[2].note, 'publications.versionRequests 4 · Production')
  assert.equal(events[3].note, 'publications.versionRequests 4')
  assert.equal(eventsOf([version(9), version(8), version(7), version(6), version(5), version(4)], 0).length, 5)
})

test('a moment reads as today or yesterday with its time, and as a date before that', () => {
  assert.equal(momentText(0), '')
  assert.equal(momentText(1), 'time.yesterdayAt {"time":"18:40"}')
  assert.equal(momentText(5), 'on a day')
})
