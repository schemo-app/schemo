import type { Collection } from '../../bindings/schemo/internal/domain'
import { walkTree } from './collectionTree'

export interface Place {
  id: string
  /** Hierarchical path from root to current collection (e.g. `['Root', 'Folder']`). */
  path: string[]
  /** Number of direct request items in this collection level. */
  requests: number
}

export function collectionPlaces(tree: Collection[]): Place[] {
  return Array.from(walkTree(tree), ({ collection, ancestors }) => ({
    id: collection.id,
    path: [...ancestors, collection].map(({ name }) => name),
    requests: collection.items?.length ?? 0,
  }))
}