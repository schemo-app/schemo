# Schemo

Desktop HTTP client: Go, Wails v3, SQLite, goja; Vue 3 window. Read
[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) before editing and [docs/DATA.md](docs/DATA.md) before
touching storage, sync or secrets.

## Commands

```bash
task dev                  # Go + Vite with hot reload
task test                 # gofmt, vet, staticcheck, Go tests, frontend checks
task generate:bindings    # after changing a bound Go method or type
task web:test             # frontend regressions
task translations:check   # catalogues
task modernize            # go fix: rewrite Go to the idioms of the go.mod version
task go:guidelines        # modern Go guidelines for the go.mod version
task list               # shows the rest.
```


## Rules

- Business rules, persistence, networking and secrets stay in Go; Vue renders and edits.
- One package per feature; services are named after what they serve. Add an interface only at a
  real boundary. Names follow the glossary in docs/ARCHITECTURE.md.
- Never hand-edit `frontend/bindings`; regenerate them.
- Tests use temporary SQLite (`dbtest.New`). Never open, reset or migrate the working database to
  verify a change.
- English in code, comments, test names and fixtures; read localized expectations from the
  catalogues.
- Comments say why and what must stay true, not what the next line does.
- Source CSS stays readable: one declaration per line, a blank line between rules.
- The app has not been publicly released: no backward compatibility for the schema or the protocol.

## Modern Go

The [JetBrains go-modern-guidelines](https://github.com/JetBrains/go-modern-guidelines) skill is
vendored in [.agents/skills/use-modern-go](.agents/skills/use-modern-go/SKILL.md). Before editing Go,
run `task go:guidelines` (or the skill's `run-tool.sh list --file-path <file>`), read the whole list
and follow it: `new(value)` over pointer helpers, `errors.AsType`, `wg.Go`, `t.Context()`,
`for range n`, `slices`/`maps`, `min`/`max`, `cmp.Or`, `strings.Cut`/`SplitSeq`. `task lint` fails
while `go fix` still has something to modernize.

## Secrets

- Refresh tokens live only in the OS credential store.
- Secret variable values never appear in normal DTOs, logs, search or collection exports.
- MCP masks secret values and never exposes account credentials, keyring entries or its own token.

## Design

The design handoff in `../handoff` is the source of truth for layout and dimensions. Reuse the
palette and `ui/` primitives before adding tokens or icons.

## Modern web

The [Chrome Modern Web Guidance](https://developer.chrome.com/docs/modern-web-guidance) skill is
installed in [.agents/skills/modern-web-guidance](.agents/skills/modern-web-guidance/SKILL.md)
(`skills-lock.json` pins it; `npx modern-web-guidance@latest update` refreshes it). Before writing
HTML, CSS or browser-side TypeScript, search and retrieve the guides for the pattern at hand and
follow them, adapted to Vue and reka-ui. `task web:scan` lists legacy patterns it can detect.

**Browser support:** the window runs in the system webview: WKWebView on macOS 12 and later,
WebView2 on Windows, WebKitGTK 4.1 on Linux. Tailwind 4 already needs Safari 16.4, so this
project's Baseline target is **Baseline 2023**. A newer feature goes in only as a progressive
enhancement that leaves the design unchanged where it is missing (`@supports`, feature detection),
with no polyfills.

- Semantics first: buttons for actions, landmarks for the window's regions, headings for page
  titles, tab and list roles where reka-ui does not give them. Every icon-only control has a name.
- Enter that submits or commits checks `isComposing` (`lib/keys.ts`), so IME input is never cut off.
- Inputs that hold identifiers (URLs, keys, names of variables) turn off spellcheck, autocorrect and
  autocapitalize.
- CSS lives in `src/styles/` by area, imported in order by `style.css`; components keep their own
  rules scoped. Prefer logical properties, tokens over literals, `:focus-visible` rings, and honour
  `prefers-reduced-motion` and `forced-colors`.
- Untrusted HTML (Markdown, responses) goes through DOMPurify before `v-html`.
