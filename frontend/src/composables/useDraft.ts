import { computed, ref, shallowRef } from 'vue'
import { useDebounceFn } from '@vueuse/core'
import {
  BodyKind,
  RowKind,
  Protocol,
  type ProtocolOptions,
  type Auth,
  type Draft,
  type FormRow,
  type Record as RequestRecord,
  type Row,
} from '../../bindings/schemo/internal/domain'
import { type Format, type Reading } from '../../bindings/schemo/internal/convert/command'
import {
  Drafts,
  type Copy,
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

/** What the editor is told about the tab it edits for. */
export interface DraftTarget {
  /** Whether the draft is a tab's, written down a pause after each edit. */
  persisted: () => boolean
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
      structure: JSON.stringify({
        method: d.method,
        protocol: d.protocol,
        options: d.options,
        bodyKind: d.bodyKind,
        form: d.form,
        bodyFile: d.bodyFile,
        params: d.params,
        headers: d.headers,
        pathParams: d.pathParams,
        auth: [d.auth?.type, fields],
      }),
      url: d.url,
      body: d.body,
    }
  }

  const standing = computed(() => standingOf(current.value))
  const base = shallowRef<Standing | null>(null)
  const changed = computed(() => {
    const was = base.value
    const now = standing.value
    if (!was || !now) return false
    return now.structure !== was.structure || now.url !== was.url || now.body !== was.body
  })

  /** Takes where the draft stands as the base nothing has changed from: an open, a paste, a send,
   *  a save. */
  function remember() {
    base.value = standing.value
  }

  // A tab's draft is written a pause after the last edit; `flush` writes it at once. The write is
  // chained so two saves never cross, and the draft written is the one standing when it leaves.
  let dirty = false
  let writing: Promise<boolean> = Promise.resolve(true)
  const saveLater = useDebounceFn(() => void flush(), FLUSH_MS)

  function flush(): Promise<boolean> {
    writing = writing.then(async () => {
      const saved = current.value
      if (!dirty || !saved || !target.persisted()) return true
      dirty = false
      const ok = await runOrToast(Drafts.Save(saved), 'request.editFailed')
      // Still unsaved, unless another draft took its place meanwhile.
      if (!ok && current.value?.id === saved.id) dirty = true
      return ok
    })
    return writing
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

  /** Opens a draft as the one being edited, with nothing unsaved in it. */
  function load(d: Draft) {
    dirty = false
    asked += 1
    const previous = current.value?.protocol
    current.value = followUrl(d)
    if (previous !== d.protocol) openChip.value = firstChip(d.protocol)
    preview.value = null
    remember()
    void refreshPreview()
  }

  /** Forgets the draft: a closed tab writes nothing more and asks for nothing more. */
  function abandon() {
    sending.close()
    dirty = false
    asked += 1
    current.value = null
  }

  function apply(next: Draft) {
    current.value = next
    dirty = true
    if (target.persisted()) void saveLater()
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

  /** A pasted command replaces the request; the draft keeps its id and its environment. */
  async function pasteCommand(text: string): Promise<Reading | null> {
    const pasted = await callOrToast(Drafts.Paste(text), 'request.editFailed')
    if (!pasted) return null
    const d = current.value
    if (pasted.draft && d) {
      apply(followUrl({ ...pasted.draft, id: d.id }))
      openChip.value = firstChip(pasted.draft.protocol)
      remember()
    }
    return pasted.reading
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
  const { loading, stopping, pendingSendId, sentIds, send, startSeed, claim, cancel, failSend, finishSend } = sending

  const {
    scriptsFor, scripts, chain, captures, loadScripts, saveScripts, appendPostScript, saveCaptures, inheritedScript,
  } = useDraftScripts(target.scriptsLevel)

  const openChip = ref<ChipName | null>('params')

  function setOpenChip(chip: ChipName | null) {
    openChip.value = chip
  }

  return {
    current: draft,
    changed,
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
    stopping,
    pendingSendId,
    sentIds,
    send,
    startSeed,
    claim,
    cancel,
    failSend,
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
