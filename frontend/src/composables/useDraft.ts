import { computed, ref, shallowRef } from 'vue'
import { useDebounceFn } from '@vueuse/core'
import {
  AuthType,
  BodyKind,
  RowKind,
  Protocol,
  type ProtocolOptions,
  type Auth,
  type Draft,
  type DraftID,
  type FormRow,
  type Record as RequestRecord,
  type Row,
} from '../../bindings/schemo/internal/domain'
import { type Format, type Reading } from '../../bindings/schemo/internal/convert/command'
import {
  Drafts,
  type Copy,
  type Editor,
  type Preview,
} from '../../bindings/schemo/internal/request'
import { t } from '../i18n'
import { followUrl, mintRowId, writeParams } from '../lib/draftRows'
import { FLUSH_MS } from './useDeferredWrite'
import { useDraftScripts } from './useDraftScripts'
import { useDraftSend } from './useDraftSend'
import { NO_AUTH, type ChipName } from '../lib/requestSource'
import { callOrToast, runOrToast } from '../lib/calls'
import { firstChip, protocolOf } from '../lib/protocol'

/** A pasted text as it was read, and the way back when it replaced a request. */
export interface Pasted {
  reading: Reading
  undo?: () => void
}

/** What the editor is told about the tab it edits for. */
export interface DraftTarget {
  finished: (record: RequestRecord) => Promise<void>
  scriptsLevel: () => string | null
}

/** Fields a row patch may change; a path row's name is its address's. */
export interface RowPatch {
  name?: string
  value?: string
  enabled?: boolean
  description?: string
  src?: string
  file?: boolean
}

/** The request being composed: edits apply here, and Go saves, previews or sends the whole draft. */
export function useDraft(target: DraftTarget) {
  const current = shallowRef<Draft | null>(null)
  const preview = shallowRef<Preview | null>(null)

  const draft = computed(() => current.value)
  const url = computed(() => current.value?.url ?? '')
  const body = computed(() => current.value?.body ?? '')
  const method = computed(() => current.value?.method ?? 'GET')
  const protocol = computed(() => current.value?.protocol ?? Protocol.$zero)
  const options = computed(() => current.value?.options ?? null)
  const params = computed(() => current.value?.params ?? [])
  const headers = computed(() => current.value?.headers ?? [])
  const pathParams = computed(() => current.value?.pathParams ?? [])
  const auth = computed<Auth>(() => current.value?.auth ?? NO_AUTH)
  const bodyKind = computed(() => current.value?.bodyKind ?? BodyKind.BodyRaw)
  const form = computed(() => current.value?.form ?? [])
  const bodyFile = computed(() => current.value?.bodyFile ?? '')
  const projected = computed(() => preview.value?.projected ?? [])
  const auto = computed(() => preview.value?.auto ?? [])
  const token = computed(() => preview.value?.token ?? null)
  const inherited = computed(() => preview.value?.inherited ?? null)
  const missing = computed(() => preview.value?.missing ?? [])
  const enabledParamsCount = computed(() => params.value.filter((param) => param.enabled && param.name.trim()).length)
  const enabledHeadersCount = computed(
    () => headers.value.filter((header) => header.enabled && header.name.trim()).length
  )
  const hasBody = computed(() => {
    const d = current.value
    if (!d) return false
    switch (d.bodyKind) {
      case BodyKind.BodyForm:
        return form.value.some((row) => row.enabled && row.name.trim())
      case BodyKind.BodyBinary:
        return bodyFile.value !== ''
      default:
        return d.body.trim().length > 0
    }
  })

  // Where the draft is written: its own workspace, even when the window has since opened another.
  let home = ''
  // Whether it edits a saved request, which is then the only thing its changes are told by.
  let bound = false
  // The version of the saved request to edit from, when it is no longer the one these edits started from.
  const newer = shallowRef<Draft | null>(null)

  // Bodies are compared as is (they can be megabytes and this runs per keystroke); the rest serialised.
  interface Standing {
    structure: string
    url: string
    body: string
  }

  function standingOf(d: Draft | null): Standing | null {
    if (!d) return null
    const fields = Object.entries(d.auth?.fields ?? {})
      .sort(([a], [b]) => (a < b ? -1 : 1))
      .flat()
      .join('\u0000')
    return {
      // Row ids are the window's own: a request may be read with new ones every time.
      structure: JSON.stringify({
        method: d.method,
        // Go leaves an empty field out or sends it as null; either way it is the same request.
        protocol: d.protocol || '',
        options: d.options ?? null,
        bodyKind: d.bodyKind || BodyKind.BodyRaw,
        form: d.form ?? [],
        bodyFile: d.bodyFile || '',
        params: d.params ?? [],
        headers: d.headers ?? [],
        pathParams: d.pathParams ?? [],
        auth: [d.auth?.type || AuthType.AuthNone, fields],
      }, (key, value) => (key === 'id' ? undefined : value)),
      url: d.url,
      body: d.body,
    }
  }

  const standing = computed(() => standingOf(current.value))
  const base = shallowRef<Standing | null>(null)
  const blank = standingOf({
    id: '' as DraftID, method: 'GET', url: '', body: '', bodyKind: BodyKind.BodyRaw,
    params: [], headers: [], pathParams: [], form: [], auth: NO_AUTH, settled: true,
  })
  const differs = (now: Standing | null, was: Standing | null) =>
    !!was && !!now && (now.structure !== was.structure || now.url !== was.url || now.body !== was.body)
  const changed = computed(() => differs(standing.value, base.value))

  /** Takes where a new request stands as nothing unsaved: after a paste, a send, a copy into a
   *  collection. A saved request stays changed until it is saved. */
  function remember(settled = current.value) {
    if (bound || !settled || !current.value) return
    base.value = standingOf(settled)
    // Written down as well, or the request would ask to be saved after a restart.
    dirty = true
    void saveLater()
  }

  // A draft is written a pause after the last edit; `flush` writes it at once. The writes are chained
  // so two never cross, and the draft written is the one standing when it leaves.
  let dirty = false
  let writing: Promise<boolean> = Promise.resolve(true)
  const saveLater = useDebounceFn(() => void flush(), FLUSH_MS)

  function queue(write: () => Promise<boolean>): Promise<boolean> {
    writing = writing.then(write)
    return writing
  }

  // Edits of a saved request are kept only while they differ from it; a new request is kept with
  // whether anything in it is unsaved.
  function put(edited: Draft): Promise<boolean> {
    const unsaved = differs(standingOf(edited), base.value)
    const write = !bound ? Drafts.Save(home, { ...edited, settled: !unsaved })
      : unsaved ? Drafts.Save(home, edited) : Drafts.Discard(home, edited.id)
    return runOrToast(write, 'request.editFailed')
  }

  function flush(): Promise<boolean> {
    return queue(async () => {
      const edited = current.value
      if (!dirty || !edited) return true
      dirty = false
      const ok = await put(edited)
      // Still unsaved, unless another draft took its place meanwhile.
      if (!ok && current.value?.id === edited.id) dirty = true
      return ok
    })
  }

  /** Throws away what is written down of the draft; the caller reads it anew. */
  function discard(): Promise<boolean> {
    const id = current.value?.id
    dirty = false
    return queue(async () => !id || (await runOrToast(Drafts.Discard(home, id), 'request.editFailed')))
  }

  // The preview is asked a moment after the edits stop; an answer for a draft that has since moved
  // on is dropped.
  let asked = 0
  const previewLater = useDebounceFn(() => void refreshPreview(), 150)

  async function refreshPreview() {
    const d = current.value
    if (!d) return
    const ask = ++asked
    let fresh: Preview
    try {
      fresh = await Drafts.Preview(d)
    } catch {
      return
    }
    if (ask === asked && current.value?.id === d.id) preview.value = fresh
  }

  /** Opens a draft as the one being edited. What is unsaved in it is told from the saved request,
   *  when there is one, and by a new request itself. */
  function load(opened: Editor) {
    const d = opened.draft
    dirty = false
    asked += 1
    home = opened.workspace
    bound = !!opened.saved
    const previous = current.value?.protocol
    // Edits written down before their origin was kept have none: they are taken as made from this one.
    current.value = followUrl({ ...d, origin: d.origin || opened.saved?.origin })
    if (previous !== d.protocol) openChip.value = firstChip(d.protocol)
    preview.value = null
    base.value = opened.saved || d.settled !== false ? standingOf(followUrl(opened.saved ?? d)) : blank
    newer.value = isStale(d, opened.saved) ? opened.saved! : null
    void refreshPreview()
  }

  const isStale = (d: Draft, saved: Draft | null | undefined) =>
    !!saved?.origin && !!d.origin && saved.origin !== d.origin

  /** Takes the request as just saved, in place or as a new one of a collection. What was typed while
   *  it was being saved is still unsaved. */
  function settle(opened: Editor, sent: Draft) {
    const now = current.value
    if (!now || now === sent) {
      load({ ...opened, draft: { ...opened.draft, inactiveProtocols: sent.inactiveProtocols } })
      return
    }
    const saved = opened.saved ?? opened.draft
    home = opened.workspace
    bound = !!opened.saved
    newer.value = null
    base.value = standingOf(followUrl(saved))
    apply({ ...now, id: saved.id, origin: saved.origin, auth: now.auth === sent.auth ? saved.auth : now.auth })
  }

  /** Takes the saved request as it is now, after something else may have changed it: an untouched
   *  draft follows it, and an edited one is only marked. */
  function refresh(opened: Editor) {
    const now = current.value
    if (!now || !opened.saved) return
    if (now.origin === opened.saved.origin) newer.value = null
    else if (changed.value) newer.value = opened.saved
    else load({ ...opened, draft: { ...opened.saved, inactiveProtocols: now.inactiveProtocols } })
  }

  /** Lets the next save replace the newer version: whoever edits has been told of it. */
  function replaceNewer() {
    const seen = newer.value
    if (!seen) return
    newer.value = null
    base.value = standingOf(followUrl(seen))
    edit((d) => ({ ...d, origin: seen.origin }))
  }

  /** Goes on as a new request under another draft: the saved one is gone, and its edits are not. */
  function detach(id: DraftID) {
    const d = current.value
    if (!d) return
    bound = false
    newer.value = null
    base.value = blank
    apply({ ...d, id, origin: undefined, settled: false })
    // Scripts are written beside a stored draft, so the draft goes first.
    void flush().then((stored) => { if (stored) void copyScripts(id) })
  }

  /** Forgets the draft of a closed tab once its last keystrokes are written: the tab may have closed
   *  because another workspace opened. */
  function abandon() {
    sending.close()
    const left = current.value
    if (dirty && left) void queue(() => put(left))
    dirty = false
    asked += 1
    current.value = null
  }

  function apply(next: Draft) {
    current.value = next
    dirty = true
    void saveLater()
    void previewLater()
  }

  function edit(change: (d: Draft) => Draft) {
    const d = current.value
    if (d) apply(change(d))
  }

  const setUrl = (text: string) => edit((d) => followUrl({ ...d, url: text }))
  const setBody = (text: string) => edit((d) => ({ ...d, body: text }))
  function setMethod(method: string, protocol = Protocol.$zero) {
    if (loading.value) return
    edit(draft => {
      const previous = draft.protocol ?? Protocol.$zero
      if (previous === protocol) return { ...draft, method }
      openChip.value = firstChip(protocol)
      const inactive = {
        ...draft.inactiveProtocols,
        [previous]: {
          body: draft.body,
          bodyKind: draft.bodyKind,
          form: draft.form ?? [],
          bodyFile: draft.bodyFile,
          options: draft.options,
        },
      }
      const next = inactive[protocol] ?? {
        body: '', form: [], bodyFile: '', options: null,
        bodyKind: protocolOf(protocol).bodyKind ?? BodyKind.BodyRaw,
      }
      delete inactive[protocol]
      return { ...draft, ...next, method, protocol, inactiveProtocols: Object.keys(inactive).length ? inactive : undefined }
    })
  }

  function setOptions(patch: Partial<ProtocolOptions>) {
    edit(draft => ({ ...draft, options: { ...draft.options, ...patch } }))
  }
  const setAuth = async (value: Auth) => edit((d) => ({ ...d, auth: value }))
  const setBodyKind = async (kind: BodyKind) => edit((d) => ({ ...d, bodyKind: kind }))
  const setBodyFile = async (path: string) => edit((d) => ({ ...d, bodyFile: path.trim() }))

  type ListKey = 'params' | 'headers' | 'form' | 'pathParams'
  const listOf: Record<RowKind, ListKey> = {
    [RowKind.RowParams]: 'params',
    [RowKind.RowHeaders]: 'headers',
    [RowKind.RowForm]: 'form',
    [RowKind.RowPathParams]: 'pathParams',
    [RowKind.$zero]: 'params',
  }

  // A parameter list that changed writes the address again: the address is what goes out, and the
  // rows are only how it is edited.
  function withList(d: Draft, kind: RowKind, rows: (Row | FormRow)[]): Draft {
    const next = { ...d, [listOf[kind]]: rows } as Draft
    return kind === RowKind.RowParams ? writeParams(next) : next
  }

  async function addRow(kind: RowKind, name: string, value = ''): Promise<string> {
    name = name.trim()
    if (!name || kind === RowKind.RowPathParams || !current.value) return ''
    const id = mintRowId()
    edit((d) => withList(d, kind, [...(d[listOf[kind]] ?? []), { id, name, value, enabled: true }]))
    return id
  }

  async function removeRow(kind: RowKind, row: string) {
    if (kind === RowKind.RowPathParams) return
    edit((d) => withList(d, kind, (d[listOf[kind]] ?? []).filter((one) => one.id !== row)))
  }

  async function patchRow(kind: RowKind, row: string, patch: RowPatch) {
    // A path row's name is its address's and it is always on: only its value and description move.
    const allowed: RowPatch =
      kind === RowKind.RowPathParams ? { value: patch.value, description: patch.description } : patch
    const defined = Object.fromEntries(Object.entries(allowed).filter(([, v]) => v !== undefined))
    edit((d) =>
      withList(
        d,
        kind,
        (d[listOf[kind]] ?? []).map((one) => (one.id === row ? { ...one, ...defined } : one))
      )
    )
  }

  const toggleRow = (kind: RowKind, row: string, enabled: boolean) => patchRow(kind, row, { enabled })

  function replaceRows(kind: RowKind, rows: Row[]) {
    if (kind !== RowKind.RowParams && kind !== RowKind.RowHeaders) return
    edit((draft) => withList(draft, kind, rows))
  }

  async function moveRow(kind: RowKind, row: string, position: number) {
    if (kind === RowKind.RowPathParams) return
    edit((d) => {
      const rows = [...(d[listOf[kind]] ?? [])]
      const at = rows.findIndex((one) => one.id === row)
      if (at < 0) return d
      const [moved] = rows.splice(at, 1)
      rows.splice(Math.min(Math.max(position, 0), rows.length), 0, moved)
      return withList(d, kind, rows)
    })
  }

  async function pickBodyFile(): Promise<string> {
    const call = Drafts.PickBodyFile(t('files.bodyFile'), t('files.allFiles'))
    return (await callOrToast(call, 'files.pickFailed')) ?? ''
  }

  /** A pasted command replaces the request; the draft keeps its id and its environment. The answer
   *  can take the request that stood there back, when it was more than an empty one. */
  async function pasteCommand(text: string): Promise<Pasted | null> {
    const pasted = await callOrToast(Drafts.Paste(text), 'request.editFailed')
    if (!pasted) return null
    const d = current.value
    if (!pasted.draft || !d) return { reading: pasted.reading }
    const was = { base: base.value, chip: openChip.value }
    const filled = differs(standingOf({ ...d, method: 'GET' }), blank)
    apply(followUrl({ ...pasted.draft, id: d.id, origin: d.origin }))
    openChip.value = firstChip(pasted.draft.protocol)
    remember()
    if (!filled) return { reading: pasted.reading }
    return {
      reading: pasted.reading,
      undo() {
        const now = current.value
        if (!now) return
        if (!bound) base.value = was.base
        openChip.value = was.chip
        apply({ ...d, id: now.id, origin: now.origin })
      },
    }
  }

  async function copyAs(format: Format): Promise<Copy | null> {
    const d = current.value
    if (!d) return null
    return (await callOrToast(Drafts.CopyAs(d, format), 'response.copyFailed')) ?? null
  }

  async function obtainAuth() {
    const d = current.value
    if (!d) return
    await callOrToast(Drafts.ObtainAuth(d), 'request.editFailed')
    await refreshPreview()
  }

  async function forgetAuth() {
    const d = current.value
    if (!d) return
    await callOrToast(Drafts.ForgetAuth(d), 'request.editFailed')
    await refreshPreview()
  }

  const sending = useDraftSend({ current, remember, finished: target.finished })
  const { loading, startedAt, stopping, pendingSendId, sentIds, send, follow, claim, cancel, failSend, refuseSend, refusal, takeRefusal, opened, finishSend } = sending

  const {
    scriptsFor, scripts, chain, captures, loadScripts, saveScripts, appendPostScript, saveCaptures, inheritedScript, copyScripts,
  } = useDraftScripts(target.scriptsLevel)

  const openChip = ref<ChipName | null>('params')

  function setOpenChip(chip: ChipName | null) {
    openChip.value = chip
  }

  return {
    current: draft,
    changed,
    outdated: computed(() => newer.value !== null),
    remember,
    url,
    body,
    method,
    protocol,
    options,
    params,
    headers,
    pathParams,
    auth,
    bodyKind,
    form,
    bodyFile,
    projected,
    auto,
    token,
    inherited,
    missing,
    enabledParamsCount,
    enabledHeadersCount,
    hasBody,
    load,
    settle,
    refresh,
    replaceNewer,
    detach,
    discard,
    abandon,
    setUrl,
    setBody,
    flush,
    copyAs,
    refreshPreview,
    setMethod,
    setOptions,
    setAuth,
    obtainAuth,
    forgetAuth,
    setBodyKind,
    setBodyFile,
    pickBodyFile,
    addRow,
    removeRow,
    replaceRows,
    patchRow,
    toggleRow,
    moveRow,
    pasteCommand,
    loading,
    startedAt,
    stopping,
    pendingSendId,
    sentIds,
    send,
    follow,
    claim,
    cancel,
    failSend,
    refuseSend,
    refusal,
    takeRefusal,
    opened,
    finishSend,
    scriptsFor,
    scripts,
    chain,
    captures,
    loadScripts,
    saveScripts,
    appendPostScript,
    saveCaptures,
    inheritedScript,
    openChip,
    setOpenChip,
  }
}
