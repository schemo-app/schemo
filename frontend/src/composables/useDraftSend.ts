import { ref, type Ref } from 'vue'
import { Protocol, type Draft, type HeaderPair, type Record as RequestRecord } from '../../bindings/schemo/internal/domain'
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
  // A new request that went out is in the history, so nothing in it is unsaved.
  remember: () => void
  finished: (record: RequestRecord) => Promise<void>
}) {
  const { current, remember } = opts
  let closed = false

  const loading = ref(false)
  const pendingSendId = ref<string | null>(null)
  const sentIds = ref<string[]>([])
  const stopping = ref(false)
  let attemptProtocol: Protocol = Protocol.$zero

  async function send(): Promise<void> {
    const d = current.value
    if (!d) return
    if (await start(d.protocol ?? Protocol.$zero, () => Drafts.Send(d), remember)) markStep('send')
  }

  /** A link of the response, asked for with the headers that response was asked with. */
  async function follow(url: string, headers: HeaderPair[] | null): Promise<void> {
    await callOrToast(start(Protocol.$zero, () => Drafts.Follow(url, headers)), 'request.sendFailed')
  }

  async function start(protocol: Protocol, call: () => Promise<string>, sentOut?: () => void): Promise<boolean> {
    if (loading.value || closed) return false
    attemptProtocol = protocol
    loading.value = true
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
    sentOut?.()
    pendingSendId.value = sent
    claim(sent)
    return true
  }

  function claim(id: string) {
    sentIds.value = [id, ...sentIds.value].slice(0, 20)
    const early = takeAnswer(id)
    if (!early) return
    if ('failed' in early || early.record.cancelled) failSend()
    else if (early.record.active) void opts.finished(early.record)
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

  async function finishSend(record: RequestRecord) {
    if (pendingSendId.value !== record.id) return
    failSend(record.id)
    await opts.finished(record)
  }

  /** No more sends: a live exchange still running is stopped. */
  function close() {
    closed = true
    if (loading.value && isLiveProtocol(attemptProtocol)) void cancel()
  }

  return { loading, stopping, pendingSendId, sentIds, send, follow, claim, cancel, failSend, finishSend, close }
}
