import { ref, shallowRef, type Ref } from 'vue'
import { Protocol, type Draft, type Failure, type Record as RequestRecord } from '../../bindings/schemo/internal/domain'
import { Drafts, History } from '../../bindings/schemo/internal/request'
import { callOrToast } from '../lib/calls'
import { takeAnswer } from '../lib/earlyAnswers'
import { isLiveProtocol } from '../lib/protocol'
import { markStep } from './useGettingStarted'

/** A draft's sends: the one in flight, the ones sent from it lately, and stopping one. An answer
 *  that reached the window before its send was claimed is picked up on the claim. Once the draft
 *  is closed nothing more goes out, and a live exchange that went out meanwhile is stopped. */
export function useDraftSend(opts: {
  current: Readonly<Ref<Draft | null>>
  // A new request that went out is in the history, so what was sent of it is not unsaved.
  remember: (sent: Draft) => void
  finished: (record: RequestRecord) => Promise<void>
}) {
  const { current, remember } = opts
  let closed = false

  const loading = ref(false)
  const startedAt = ref(0)
  const pendingSendId = ref<string | null>(null)
  const sentIds = ref<string[]>([])
  const stopping = ref(false)
  // Why the last send never went out, until the editor has shown what to do about it.
  const refusal = shallowRef<Failure | null>(null)
  let attemptProtocol: Protocol = Protocol.$zero
  // What the send in flight was made of; edits typed meanwhile are not part of it.
  let sending: Draft | null = null

  async function send(): Promise<void> {
    const d = current.value
    if (!d) return
    if (await start(d.protocol ?? Protocol.$zero, () => Drafts.Send(d), d)) markStep('send')
  }

  /** A link found in the response to this draft. */
  async function follow(url: string): Promise<void> {
    const d = current.value
    if (d) await callOrToast(start(Protocol.$zero, () => Drafts.Follow(d, url)), 'request.sendFailed')
  }

  async function start(protocol: Protocol, call: () => Promise<string>, draft: Draft | null = null): Promise<boolean> {
    if (loading.value || closed) return false
    attemptProtocol = protocol
    startedAt.value = Date.now()
    loading.value = true
    refusal.value = null
    let sent: string
    try {
      sent = await call()
    } catch (error) {
      failSend()
      throw error
    }
    if (closed) {
      if (isLiveProtocol(protocol)) await callOrToast(History.Cancel(sent), 'request.sendFailed')
      return false
    }
    pendingSendId.value = sent
    sending = draft
    claim(sent)
    return true
  }

  function claim(id: string) {
    sentIds.value = [id, ...sentIds.value].slice(0, 20)
    const early = takeAnswer(id)
    if (!early) return
    if ('failed' in early) refuseSend(id, early.failed)
    else if (early.record.cancelled) failSend()
    else if (early.record.active) void opened(early.record)
    else void finishSend(early.record)
  }

  async function cancel() {
    const id = pendingSendId.value
    if (!id || stopping.value) return
    stopping.value = true
    const stopped = await callOrToast(History.Cancel(id), 'request.sendFailed')
    if (id !== pendingSendId.value) return
    if (stopped === false) failSend(id)
    else if (stopped === undefined) stopping.value = false
  }

  function failSend(id?: string) {
    if (id && id !== pendingSendId.value) return
    pendingSendId.value = null
    loading.value = false
    stopping.value = false
  }

  /** A send that ended before anything went out, and why. */
  function refuseSend(id: string, why: Failure | null) {
    if (id !== pendingSendId.value) return
    failSend(id)
    refusal.value = why
  }

  function takeRefusal(): Failure | null {
    const why = refusal.value
    refusal.value = null
    return why
  }

  // Go gives an id before the request is put together, so only a record says that it went out.
  function wentOut() {
    if (sending) remember(sending)
    sending = null
  }

  /** The live exchange of the send in flight is open. */
  async function opened(record: RequestRecord) {
    if (pendingSendId.value !== record.id) return
    wentOut()
    await opts.finished(record)
  }

  async function finishSend(record: RequestRecord) {
    if (pendingSendId.value !== record.id) return
    if (!record.skipped) wentOut()
    failSend(record.id)
    await opts.finished(record)
  }

  /** No more sends: a live exchange still running is stopped. */
  function close() {
    closed = true
    if (loading.value && isLiveProtocol(attemptProtocol)) void cancel()
  }

  return { loading, startedAt, stopping, pendingSendId, sentIds, send, follow, claim, cancel, failSend, refuseSend, refusal, takeRefusal, opened, finishSend, close }
}
