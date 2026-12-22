import { computed, ref } from 'vue'
import { MCP as MCPService, type ConfirmRequest, type MCPStatus } from '../../bindings/schemo/internal/agent'
import { useWailsEvent } from './useWailsEvent'

const status = ref<MCPStatus | null>(null)
const question = ref<ConfirmRequest | null>(null)

useWailsEvent('mcp:changed', (event) => {
  status.value = (event.data as MCPStatus | null) ?? null
})

useWailsEvent('mcp:confirm', (event) => {
  question.value = (event.data as ConfirmRequest | null) ?? null
})

const running = computed(() => status.value?.running === true)
const failed = computed(() => status.value?.failed === true)
const agents = computed(() => status.value?.agents ?? [])
const command = computed(() => status.value?.command ?? [])

/** Composable for the MCP server's state and the two answers the window owes it. */
export function useMcp() {
  return {
    status,
    running,
    failed,
    agents,
    command,
    question,
    loadMCP,
    scanAgents,
    answerSend,
  }
}

/** Reads the state once on open: the events arrive when something changes, and a window that opens
    after an agent has already called has nothing coming to it. */
async function loadMCP(): Promise<void> {
  try {
    status.value = await MCPService.Status()
  } catch {
    // Nothing to draw but "off", which is what the state starts as.
  }
}

/** Looks for agents on this computer again: one may have been installed since the app started. */
async function scanAgents(): Promise<void> {
  try {
    status.value = await MCPService.Scan()
  } catch {
    // The list stays as it was last read.
  }
}

/** The window's decision on a send that is waiting for it. The question is cleared here: it is
    answered once, and a sheet that stayed open would be a second answer to nothing. */
function answerSend(allow: boolean): void {
  const ask = question.value
  question.value = null
  if (!ask) return
  void MCPService.Answer(ask.id, allow)
}
