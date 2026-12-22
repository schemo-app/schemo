import { computed, watch } from 'vue'
import { useCollectionsStore } from '../stores/collections'
import { usePublicationsStore } from '../stores/publications'
import { findCollection } from '../lib/collectionTree'
import { callOrToast } from '../lib/calls'
import type { CollectionRun, LevelRow, Scripts } from '../../bindings/schemo/internal/domain'
import { Scripts as ScriptsService } from '../../bindings/schemo/internal/script'
import { Collections } from '../../bindings/schemo/internal/workspace'
import { Runs } from '../../bindings/schemo/internal/request'
import { useLevelRun } from './useLevelRun'
import { useWorkspaceSnapshot } from './useWorkspaceSnapshot'

/**
 * What a collection page reads about its level: the collection itself, the requests it holds, its
 * scripts, its last run and, while `showRuns` holds, the runs before it. A collections tab names
 * its collection, and a request tab names the collection that holds its node — the same answer
 * the tree highlights by.
 */
export function useCollectionLevel(showRuns: () => boolean) {
  const collections = useCollectionsStore()
  const publications = usePublicationsStore()

  const level = computed(() => findCollection(collections.tree, collections.collectionId))
  const levelId = computed(() => level.value?.id ?? '')
  const title = computed(() => level.value?.name ?? '')

  const contentsSnapshot = useWorkspaceSnapshot<LevelRow[]>([])
  const scriptsSnapshot = useWorkspaceSnapshot<Scripts | null>(null)

  watch(
    levelId,
    (id, _, onCleanup) => {
      const reset = () => {
        contentsSnapshot.reset()
        scriptsSnapshot.reset()
      }
      onCleanup(reset)
      if (!id) return
      void publications.mark(id)
      void collections.loadLastRun(id)
    },
    { immediate: true }
  )

  // Sync can fill an already open collection after its first page was empty.
  watch(level, (collection) => {
    if (!collection) return
    const id = collection.id
    void callOrToast(contentsSnapshot.take(Collections.Contents(id).then(rows => rows ?? [])), 'collections.contentsFailed')
    void callOrToast(scriptsSnapshot.take(ScriptsService.Scripts(id)), 'collections.readFailed')
  }, { immediate: true })

  const requests = contentsSnapshot.state
  const { run, tableRows, resultOf } = useLevelRun(levelId, requests)
  const runList = useWorkspaceSnapshot<CollectionRun[]>([])
  const runs = runList.state

  watch([levelId, showRuns, () => run.value?.id, () => run.value?.finishedAt], ([id, visible], previous, onCleanup) => {
    if (previous && id !== previous[0]) runList.reset()
    if (!id || !visible) return
    onCleanup(() => runList.reset(runs.value))
    const list = Runs.List(id, '').then(items => items ?? []).catch((error: unknown) => {
      // Vite can reload before the Go process has the new binding.
      if (error instanceof Error && /^Binding call failed: unknown bound method id \d+$/.test(error.message.trim())) return []
      throw error
    })
    void callOrToast(runList.take(list), 'collections.readFailed')
  }, { immediate: true })

  const runCount = computed(() => runs.value.length + (run.value && !runs.value.some(item => item.id === run.value?.id) ? 1 : 0))

  return {
    level, levelId, title,
    requests, loading: contentsSnapshot.loading, scripts: scriptsSnapshot.state, saveScripts: scriptsSnapshot.replace,
    run, tableRows, resultOf, runs, runsLoading: runList.loading, runCount,
  }
}
