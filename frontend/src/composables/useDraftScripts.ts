import { computed, ref } from 'vue'
import type { Capture, Scripts } from '../../bindings/schemo/internal/domain'
import { Scripts as ScriptsService, type Level } from '../../bindings/schemo/internal/script'
import { callOrToast } from '../lib/calls'

/** The scripts of the level a draft belongs to, with the chain of levels above it that can hand
 *  their scripts down. `level` names the level, or null for a draft that belongs to none. */
export function useDraftScripts(level: () => string | null) {
  const scriptsFor = ref<string | null>(null)
  const scripts = ref<Scripts | null>(null)
  const chain = ref<Level[]>([])
  let scriptWrites: Promise<unknown> = Promise.resolve()

  async function readChain(id: string, own: Scripts | null) {
    const levels = await callOrToast(ScriptsService.Chain(id), 'request.readFailed')
    if (levels === undefined || level() !== id) return
    scriptsFor.value = id
    scripts.value = own
    chain.value = levels ?? []
  }

  async function loadScripts() {
    const id = level()
    if (!id) return
    const own = await callOrToast(ScriptsService.Scripts(id), 'request.readFailed')
    if (own !== undefined) await readChain(id, own)
  }

  // Appending a check reads after queued editor saves, so it cannot replace a recent edit.
  function writeScripts(id: string, read: () => Promise<Scripts | null | undefined>): Promise<boolean> {
    const writing = scriptWrites.then(async () => {
      const written = await read()
      if (written === undefined) return false
      const saved = await callOrToast(ScriptsService.SaveScripts(id, written), 'request.editFailed')
      if (saved === undefined) return false
      await readChain(id, saved)
      return true
    })
    scriptWrites = writing.catch(() => {})
    return writing
  }

  async function saveScripts(pre: string, post: string, off: { pre: boolean; post: boolean }) {
    const id = level()
    if (!id) return true
    return await writeScripts(id, async () => pre.trim() || post.trim()
      ? { pre, post, preOff: off.pre && !!pre.trim(), postOff: off.post && !!post.trim() }
      : null
    )
  }

  function appendPostScript(statement: string): Promise<boolean> {
    const id = level()
    if (!id) return Promise.resolve(false)
    return writeScripts(id, async () => {
      const own = await callOrToast(ScriptsService.Scripts(id), 'request.readFailed')
      if (own === undefined) return undefined
      return {
        pre: own?.pre ?? '',
        preOff: own?.preOff ?? false,
        post: [own?.post?.trimEnd(), statement].filter(Boolean).join('\n'),
        postOff: own?.postOff ?? false,
      }
    })
  }

  const captures = computed<Capture[]>(() => scripts.value?.captures ?? [])

  async function saveCaptures(list: Capture[]) {
    const id = level()
    if (!id) return
    const saved = await callOrToast(ScriptsService.SaveCaptures(id, list), 'request.editFailed')
    if (saved !== undefined) await readChain(id, saved)
  }

  /** Gives another request the scripts held here: the one they belong to is gone. */
  async function copyScripts(id: string) {
    const own = scripts.value
    if (!own) return
    const saved = await callOrToast(ScriptsService.SaveScripts(id, own), 'request.editFailed')
    if (saved !== undefined && own.captures?.length) {
      await callOrToast(ScriptsService.SaveCaptures(id, own.captures), 'request.editFailed')
    }
    if (saved !== undefined && level() === id) await loadScripts()
  }

  function inheritedScript(scope: 'pre' | 'post'): { text: string; name: string } | null {
    const own = level()
    for (let i = chain.value.length - 1; i >= 0; i -= 1) {
      const level = chain.value[i]
      if (level.nodeId === own) continue
      if (scope === 'pre' ? level.scripts?.preOff : level.scripts?.postOff) continue
      const text = scope === 'pre' ? level.scripts?.pre : level.scripts?.post
      if (text?.trim()) return { text, name: level.name }
    }
    return null
  }

  return { scriptsFor, scripts, chain, captures, loadScripts, saveScripts, appendPostScript, saveCaptures, inheritedScript, copyScripts }
}
