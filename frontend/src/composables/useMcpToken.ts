import { computed, ref } from 'vue'
import type { MCPSettings, Settings } from '../../bindings/schemo/internal/domain'
import { useSettings } from './useSettings'
import { useMcp } from './useMcp'
import { useCopyFeedback } from './useCopyFeedback'
import type { useFailure } from './useFailure'
import { prettyJson } from '../lib/json'
import { MCP } from '../lib/layout'

type Attempt = ReturnType<typeof useFailure>['attempt']

/**
 * The MCP server's token and the agent config that carries it. The token's value is not in the
 * settings the window mirrors: it arrives when the eye is opened and is dropped when it is closed.
 * What is always there is the fact and the tail.
 */
export function useMcpToken(opts: {
  mcp: () => MCPSettings | null
  attempt: Attempt
  /** A rotation answers fresh settings. */
  rotated: (saved: Settings) => void
}) {
  const { rotateMCPToken } = useSettings()
  const { revealToken } = useMcp()
  const { copied, copy } = useCopyFeedback<'token' | 'config'>(2000)
  const shown = ref(false)
  const rotated = ref(false)
  const revealed = ref('')

  const tail = computed(() => opts.mcp()?.tokenTail ?? '')
  const masked = computed(() =>
    opts.mcp()?.hasToken ? `${MCP.tokenPrefix}${'•'.repeat(20)}${tail.value}` : ''
  )
  const tokenShown = computed(() => (shown.value ? revealed.value : masked.value))
  const config = computed(() =>
    agentConfig(shown.value ? revealed.value : `${MCP.tokenPrefix}…${tail.value}`)
  )

  function agentConfig(token: string): string {
    return prettyJson({
      mcpServers: {
        schemo: {
          url: `http://127.0.0.1:${opts.mcp()?.port ?? 0}/mcp`,
          headers: { Authorization: `Bearer ${token}` },
        },
      },
    })
  }

  async function rotate(): Promise<void> {
    rotated.value = true
    // The value that was on screen is not the one the server now accepts, so it goes.
    shown.value = false
    revealed.value = ''
    const saved = await opts.attempt(() => rotateMCPToken())
    if (saved) opts.rotated(saved)
  }

  // Revealed values are retained only while the eye is open.
  async function toggle(): Promise<void> {
    if (shown.value) {
      shown.value = false
      revealed.value = ''
      return
    }
    const token = await opts.attempt(() => revealToken())
    if (token === undefined) return
    revealed.value = token
    shown.value = true
  }

  async function copyToken(): Promise<void> {
    const token = await opts.attempt(() => revealToken())
    if (token) await copy(token, 'token')
  }

  async function copyConfig(): Promise<void> {
    const token = await opts.attempt(() => revealToken())
    if (token) await copy(agentConfig(token), 'config')
  }

  return { shown, rotated, tokenShown, config, copied, rotate, toggle, copyToken, copyConfig }
}
