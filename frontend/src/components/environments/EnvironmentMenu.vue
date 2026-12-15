<script setup lang="ts">
import { computed, ref } from 'vue'
import { DropdownMenuGroup, DropdownMenuRadioGroup } from 'reka-ui'
import NoMatches from '../ui/NoMatches.vue'
import Icon from '../ui/Icon.vue'
import SearchField from '../ui/SearchField.vue'
import DropdownMenuContent from '../ui/DropdownMenuContent.vue'
import DropdownMenuChoice from '../ui/DropdownMenuChoice.vue'
import DropdownMenuItem from '../ui/DropdownMenuItem.vue'
import DropdownMenuSeparator from '../ui/DropdownMenuSeparator.vue'
import { useEnvironmentsStore } from '../../stores/environments'
import { useCommands } from '../../composables/useCommands'
import { dotOf } from '../../lib/environmentPalette'
import { t } from '../../i18n'

const { selected, noneLabel, writableOnly = false, manage = true } = defineProps<{
  selected: string | null
  noneLabel: string
  writableOnly?: boolean
  manage?: boolean
}>()
const emit = defineEmits<{ select: [id: string | null] }>()
const environments = useEnvironmentsStore()
const editHint = useCommands().hint('environments')
const query = ref('')
const options = computed(() => environments.environments.filter((env) => !writableOnly || !env.readonly))
const searchable = computed(() => options.value.length > 7)
const listed = computed(() => {
  const needle = query.value.trim().toLowerCase()
  return options.value.filter((env) => !needle || env.name.toLowerCase().includes(needle))
})
</script>

<template>
  <DropdownMenuContent class="environment-menu" @close-auto-focus="query = ''">
    <SearchField v-if="searchable" v-model="query" class="search" :label="t('common.search')" @keydown.stop />
    <DropdownMenuRadioGroup :model-value="selected ?? ''">
      <DropdownMenuChoice value="" @select="emit('select', null)">
        <template #lead><span class="dot none"></span></template>
        {{ noneLabel }}
      </DropdownMenuChoice>
      <DropdownMenuSeparator />
      <DropdownMenuGroup class="options">
        <DropdownMenuChoice v-for="env in listed" :key="env.id" :value="env.id" @select="emit('select', env.id)">
          <template #lead><span class="dot" :style="{ background: dotOf(env.color ?? '') }"></span></template>
          {{ env.name }}
          <template v-if="env.readonly" #hint><Icon name="Lock" :size="12" class="lock" /></template>
        </DropdownMenuChoice>
        <NoMatches v-if="query.trim() && !listed.length" v-model="query" class="empty" @keydown.stop />
      </DropdownMenuGroup>
    </DropdownMenuRadioGroup>
    <template v-if="manage">
      <DropdownMenuSeparator />
      <DropdownMenuItem @select="environments.openSheet()">
        <span class="menu-label-text">{{ t('environments.manage') }}</span>
        <span class="menu-key">{{ editHint }}</span>
      </DropdownMenuItem>
    </template>
  </DropdownMenuContent>
</template>

<style scoped>
@reference "../../style.css";

.environment-menu {
  display: flex;
  flex-direction: column;
  width: 240px;
  min-width: 0;
  max-height: var(--reka-dropdown-menu-content-available-height);
  overflow: hidden;
}

.dot {
  flex: none;
  width: 7px;
  height: 7px;
  border-radius: 50%;
}

.dot.none {
  box-shadow: inset 0 0 0 1.5px var(--text-tertiary);
}

.lock {
  flex: none;
  font-size: var(--text-12);
  color: var(--text-tertiary);
}

.options {
  min-height: 0;
  max-height: 256px;
  overflow-y: auto;
  overscroll-behavior-y: contain;
}

.search {
  margin-bottom: 4px;
  background: var(--bg-inset);
}

.empty {
  display: block;
  padding: 7px 8px;
  font-size: var(--text-13);
  color: var(--text-tertiary);
}
</style>
