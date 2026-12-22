import { computed, ref, watch } from 'vue'
import type { JsonNode } from '../lib/jsonTree'

/** The steps of the response search through the nodes a query names. The one selected is shown as
 *  soon as it is found, so a match in a folded branch or far down a list is never only a number. */
export function useNodeSearch(opts: {
  nodes: () => ReadonlyMap<string, JsonNode>
  query: () => string
  matches: (node: JsonNode, needle: string) => boolean
  show: (node: JsonNode) => void
  report: (stats: { count: number; index: number }) => void
}) {
  const index = ref(0)
  const found = computed(() => {
    const needle = opts.query().trim().toLowerCase()
    if (!needle) return []
    return [...opts.nodes().values()].filter((node) => node.path !== '$' && opts.matches(node, needle))
  })
  const paths = computed(() => new Set(found.value.map((node) => node.path)))
  const current = computed(() => found.value[index.value]?.path ?? '')

  function go(to: number) {
    const count = found.value.length
    index.value = count ? (to + count) % count : 0
    opts.report({ count, index: index.value })
    if (count) opts.show(found.value[index.value])
  }

  watch(found, () => go(0), { immediate: true, flush: 'post' })

  return {
    isHit: (node: JsonNode) => paths.value.has(node.path),
    isCurrent: (node: JsonNode) => current.value === node.path,
    next: () => go(index.value + 1),
    prev: () => go(index.value - 1),
  }
}
