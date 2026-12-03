<script setup lang="ts">
import { computed } from 'vue'
import ManagerRail from '../ui/ManagerRail.vue'
import { useEnvironmentsStore } from '../../stores/environments'
import { useWorkspacesStore } from '../../stores/workspaces'
import { dotOf } from '../../lib/environmentPalette'
import { t } from '../../i18n'

// The globals on top, then the environments in the order the header lists them, each with how many
// variables it holds.
const environments = useEnvironmentsStore()
const workspaces = useWorkspacesStore()

function countOf(id: string | null): string {
  const named = environments.varsOf(id).filter((variable) => variable.name).length
  return named ? t('counts.variables', named) : t('common.empty')
}

const rows = computed(() => [
  {
    id: null,
    name: t('environments.globals'),
    meta: countOf(null),
    icon: 'Braces' as const,
    active: environments.editedEnvId === null,
    fixed: true,
  },
  ...environments.environments.map((env) => ({
    id: env.id as string | null,
    name: env.name,
    meta: countOf(env.id),
    initial: (env.name.trim().charAt(0) || '?').toUpperCase(),
    tint: dotOf(env.color ?? ''),
    active: env.id === environments.editedEnvId,
    readonly: env.readonly,
    readonlyHint: t('environments.readonly'),
    checked: env.id === environments.activeId,
    checkedHint: t('environments.inUse'),
  })),
])

function move(id: string, position: number) {
  const ids = environments.environments.map((env) => env.id).filter((one) => one !== id)
  ids.splice(position, 0, id)
  void environments.reorder(ids)
}
</script>

<template>
  <ManagerRail
    :rows
    :new-label="t('environments.new')"
    :title="t('environments.title')"
    :can-create="workspaces.canWrite"
    :reorderable="workspaces.canWrite"
    @select="environments.editEnv($event)"
    @create="environments.createEnv()"
    @move="move"
  />
</template>
