import { nextTick, ref } from 'vue'
import { createEventHook } from '@vueuse/core'

// A menu names the act and the open pane carries it out, so the answer lands in the right tab.

/** A gRPC call sent without a method opens the method picker in the address bar. */
export const pickOperation = createEventHook<void>()

/** The tab menu's "save to collection…" opens the panel of the tab's own bookmark. */
export const saveRequest = createEventHook<void>()

/** The menu's "find in the response" asks the viewer for its search field. */
export const searchResponse = createEventHook<void>()

/** Whether the pane on screen has an answer its field can search — what the menu's row reads. */
export const responseSearchable = ref(false)

/** Opens the menu for the selected response node. */
export const responseNodeActions = createEventHook<void>()
export const responseNodeSelected = ref(false)

// A request for something that is drawn only while its chip is open waits here until it registers,
// instead of being lost.
function deferred<T = void>() {
  let handler: ((request: T) => void) | null = null
  let held: { request: T } | null = null

  function request(what?: T): void {
    if (handler) handler(what as T)
    else held = { request: what as T }
  }

  /** Registers the thing that can carry the request out, and answers with the undo. */
  function register(onRequest: (request: T) => void): () => void {
    handler = onRequest
    if (held) {
      const { request: waiting } = held
      held = null
      onRequest(waiting)
    }
    return () => {
      handler = null
    }
  }

  return { request, register }
}

/** A stretch of the request body, in the editor's UTF-16 units. */
export interface BodySpan {
  start: number
  end: number
}

const addressField = deferred()
const bodyEditor = deferred<BodySpan>()
const requestSender = deferred<string>()

/** Asks for the caret in the address field, or keeps the request until the field is drawn. */
export function focusUrlField(): void {
  addressField.request()
}

export const registerUrlField = addressField.register

/** Sends a request that was just opened, once its editor is drawn in place of the one before it. */
export function sendRequest(id: string): void {
  void nextTick(() => requestSender.request(id))
}

export const registerRequestSender = requestSender.register

/** Selects a stretch of the request body and brings it into view, once the editor is drawn. */
export function focusBodyRange(span: BodySpan): void {
  bodyEditor.request(span)
}

export const registerBodyEditor = bodyEditor.register
