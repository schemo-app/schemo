<script setup lang="ts">
import { computed } from 'vue'
import ManagerRail from '../ui/ManagerRail.vue'
import { useCookiesStore } from '../../stores/cookies'
import { useWorkspacesStore } from '../../stores/workspaces'
import { reachLabel } from '../../lib/responseCookies'
import { t } from '../../i18n'

// Every domain of the jar with how many cookies it holds, and whether responses may add more.
const emit = defineEmits<{ (e: 'select', host: string): void; (e: 'create'): void }>()

const cookies = useCookiesStore()
const workspaces = useWorkspacesStore()

const rows = computed(() =>
  cookies.domains.map((level) => {
    const count = level.cookies?.length ?? 0
    const held = count ? t('counts.cookies', count) : t('common.empty')
    return {
      id: level.domain as string | null,
      name: reachLabel(level),
      meta: level.blocked ? t('cookies.notSavedMeta', { held }) : held,
      icon: 'Globe' as const,
      // While a cookie is being written no domain is on screen: the form is.
      active: level.domain === cookies.domain && !cookies.editing,
    }
  })
)

// Every row of this rail is a domain, so the rail's own "no scope" case never comes up here.
function select(id: string | null) {
  if (id !== null) emit('select', id)
}
</script>

<template>
  <ManagerRail
    :rows
    :title="t('cookies.title')"
    :new-label="t('cookies.newCookie')"
    :empty="t('cookies.emptyRail')"
    :can-create="workspaces.canWrite"
    @select="select"
    @create="emit('create')"
  />
</template>
