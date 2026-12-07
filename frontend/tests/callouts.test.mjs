import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { test } from 'node:test'
import { unified } from 'unified'
import remarkParse from 'remark-parse'
import remarkStringify from 'remark-stringify'
import { vite } from './vite.mjs'

const catalogs = Object.fromEntries(await Promise.all(['en', 'ru'].map(async locale =>
  [locale, JSON.parse(await readFile(new URL(`../src/i18n/locales/${locale}.json`, import.meta.url), 'utf8'))],
)))
globalThis.calloutLocale = 'ru'
globalThis.calloutCatalog = key => key.split('.').reduce((value, part) => value[part], catalogs[globalThis.calloutLocale])

// DOMPurify needs a document; what it keeps is the allow-list's concern, not the callout's.
const load = await vite({
  dompurify: 'export default { sanitize: html => html }',
  '/src/i18n/index.ts': 'export const t = key => globalThis.calloutCatalog(key)',
})
const { renderMarkdown } = await load('/src/lib/markdown.ts')
const { keepCalloutMarker } = await load('/src/lib/callouts.ts')

const title = html => html.match(/<p class="callout-title">.*?<\/svg>(.*?)<\/p>/)?.[1]

test('a quote marked with a kind is a callout titled in the window language, whatever the marker case', () => {
  const html = renderMarkdown('> [!WARNING]\n> Полностью перезаписывает **состав** набора.')
  assert.match(html, /^<div class="callout callout-warning">/)
  assert.equal(title(html), catalogs.ru.callouts.warning)
  assert.match(html, /<p>Полностью перезаписывает <strong>состав<\/strong> набора.<\/p>\n<\/div>/)
  assert.doesNotMatch(html, /\[!WARNING\]|<blockquote>/)
  assert.match(html, /<svg class="callout-icon" viewBox="0 0 24 24" aria-hidden="true">/)

  for (const locale of ['en', 'ru']) {
    globalThis.calloutLocale = locale
    for (const kind of ['note', 'tip', 'important', 'warning', 'caution']) {
      for (const marker of [kind, kind.toUpperCase(), kind[0].toUpperCase() + kind.slice(1)]) {
        const drawn = renderMarkdown(`> [!${marker}]\n> Text.`)
        assert.match(drawn, new RegExp(`^<div class="callout callout-${kind}">`))
        assert.equal(title(drawn), catalogs[locale].callouts[kind])
      }
    }
  }
  globalThis.calloutLocale = 'ru'
})

test('anything else stays an ordinary quote', () => {
  for (const source of ['> [!WARNING] on the same line', '> Text\n> [!WARNING]', '> [!DANGER]\n> Text', '> \\[!NOTE]\n> Text']) {
    const html = renderMarkdown(source)
    assert.match(html, /^<blockquote>/, source)
    assert.doesNotMatch(html, /callout/, source)
  }
})

test('nested quotes and a marker alone keep their own shape', () => {
  const nested = renderMarkdown('> [!NOTE]\n> Outer.\n>\n> > Inner.')
  assert.equal(nested.match(/<div class="callout/g).length, 1)
  assert.equal(nested.match(/<blockquote>/g).length, 1)
  assert.equal(renderMarkdown('> [!IMPORTANT]').match(/<p[ >]/g).length, 1)
})

// The visual editor serialises through remark-stringify, which escapes every `[` it writes.
const serialise = source => String(unified().use(remarkParse)
  .use(remarkStringify, { handlers: { text: keepCalloutMarker } }).processSync(source))

test('the visual editor writes a callout marker back unescaped, and only a marker', () => {
  assert.equal(serialise('> [!WARNING]\n> Полностью перезаписывает.'), '> [!WARNING]\n> Полностью перезаписывает.\n')
  assert.equal(serialise('> [!note]\n> a\n>\n> > [!TIP]\n> > b'), '> [!note]\n> a\n>\n> > [!TIP]\n> > b\n')
  assert.equal(serialise('> Text\n> [!NOTE]'), '> Text\n> \\[!NOTE]\n')
  assert.equal(serialise('> [!WARNING] same line'), '> \\[!WARNING] same line\n')
  assert.equal(serialise('[!NOTE] outside a quote'), '\\[!NOTE] outside a quote\n')
})
