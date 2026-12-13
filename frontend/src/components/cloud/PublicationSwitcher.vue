<script setup lang="ts">
import { computed, ref } from 'vue'
import { PopoverRoot as Popover, PopoverTrigger } from 'reka-ui'
import NoMatches from '../ui/NoMatches.vue'
import Icon from '../ui/Icon.vue'
import PopoverContent from '../ui/PopoverContent.vue'
import { t } from '../../i18n'

// rows are the pages to pick from: missing counts the requests a page is behind by.
const props = defineProps<{
  rows: { id: string; name: string; meta: string; behind: boolean; missing: number }[]
  selected: string
}>()
const emit = defineEmits<{ select: [id: string] }>()

const open = ref(false)
const query = ref('')
const current = computed(() => props.rows.find(row => row.id === props.selected) ?? props.rows[0])
const position = computed(() => t('publications.position', {
  n: props.rows.findIndex(row => row.id === current.value?.id) + 1,
  total: props.rows.length,
}))
const shown = computed(() => {
  const asked = query.value.trim().toLowerCase()
  return asked ? props.rows.filter(row => row.name.toLowerCase().includes(asked)) : props.rows
})

function toggle(value: boolean) {
  open.value = value
  if (value) query.value = ''
}

function pick(id: string) {
  open.value = false
  emit('select', id)
}
</script>

<template>
  <Popover :open="open" @update:open="toggle">
    <PopoverTrigger as-child>
      <button type="button" class="switch" :class="{ open }" :title="t('publications.pickPublication')">
        <span class="dot" :class="{ behind: current?.behind }"></span>
        <span class="switch-name">{{ current?.name }}</span>
        <span class="switch-count">{{ position }}</span>
        <Icon name="ChevronDown" :size="10" :stroke-width="2.4" class="switch-chevron" />
      </button>
    </PopoverTrigger>
    <PopoverContent v-if="open" class="pub-switch" align="start" :side-offset="6">
      <label class="find">
        <Icon name="Search" :size="12" />
        <input v-model="query" :placeholder="t('publications.findCollection')" autofocus />
      </label>
      <div class="rows">
        <button v-for="row in shown" :key="row.id" type="button" class="row" :class="{ active: row.id === current?.id }"
          @click="pick(row.id)">
          <span class="dot" :class="{ behind: row.behind }"></span>
          <span class="row-text">
            <span class="row-name">{{ row.name }}</span>
            <span class="row-meta">{{ row.meta }}</span>
          </span>
          <span v-if="row.missing" class="badge" :title="t('publications.changesBadge')">{{ row.missing }}</span>
        </button>
        <NoMatches v-if="!shown.length" v-model="query" class="none" />
      </div>
    </PopoverContent>
  </Popover>
</template>

<style scoped>
@reference "../../style.css";

.switch {
  @apply flex items-center min-w-0 border-0 cursor-default text-text;
  flex: 0 1 auto;
  height: 1.75rem;
  padding: 0 0.5rem 0 0.625rem;
  gap: 0.5rem;
  border-radius: 0.4375rem;
  background: var(--chip);
  font: inherit;
}

.switch:hover,
.switch.open {
  background: var(--bg-hover);
}

.dot {
  @apply flex-none rounded-full;
  width: 0.4375rem;
  height: 0.4375rem;
  background: var(--green);
}

.dot.behind {
  background: var(--warn-dot);
}

.switch-name {
  @apply min-w-0 truncate font-medium;
}

.switch-count {
  @apply flex-none text-text-tertiary;
  font-size: var(--text-12);
}

.switch-chevron {
  @apply flex-none text-text-tertiary;
}

:global(.popover.pub-switch) {
  @apply flex flex-col;
  width: 300px;
  padding: 6px;
  gap: 1px;
  border: 0;
  border-radius: 12px;
  background: var(--pop);
  backdrop-filter: var(--blur-overlay);
  box-shadow: var(--popshadow);
  font-size: var(--text-13);
  line-height: normal;
}

.find {
  @apply flex items-center flex-none text-text-tertiary;
  height: 1.875rem;
  margin: 2px 2px 6px;
  padding: 0 0.625rem;
  gap: 0.4375rem;
  border-radius: 0.4375rem;
  box-shadow: inset 0 0 0 1px var(--border-strong);
  box-sizing: border-box;
}

.find input {
  @apply flex-1 min-w-0 border-0 outline-none bg-transparent text-text;
  font: inherit;
}

.rows {
  @apply flex flex-col overflow-auto;
  max-height: 20rem;
  gap: 1px;
}

.row {
  @apply flex items-center flex-none border-0 bg-transparent text-start text-text cursor-default;
  padding: 0.375rem 0.625rem;
  gap: 0.625rem;
  border-radius: 0.4375rem;
  font: inherit;
}

.row:hover,
.row.active {
  background: var(--bg-hover);
}

.row-text {
  @apply flex flex-col flex-1 min-w-0;
  gap: 2px;
}

.row-name {
  @apply truncate font-medium;
}

.row-meta {
  @apply truncate text-text-tertiary;
  font-size: var(--text-12);
}

.badge {
  @apply flex items-center justify-center flex-none text-orange;
  box-sizing: border-box;
  min-width: 1.125rem;
  height: 1.125rem;
  padding: 0 0.3125rem;
  border-radius: 0.5625rem;
  background: color-mix(in srgb, var(--orange) 14%, transparent);
  font-size: var(--text-12);
  font-weight: 600;
}

.none {
  @apply text-center text-text-tertiary;
  padding: 0.875rem 0.625rem;
}
</style>
