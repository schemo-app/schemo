<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { PopoverRoot as Popover, PopoverTrigger } from 'reka-ui'
import Icon from '../ui/Icon.vue'
import PopoverContent from '../ui/PopoverContent.vue'
import type { RequestSource } from '../../lib/requestSource'
import { missingPlace } from '../../lib/missingPlace'
import { useEnvironmentsStore } from '../../stores/environments'
import { useToast } from '../../composables/useToast'
import { t, describeFailure } from '../../i18n'

const { source } = defineProps<{ source: RequestSource }>()

const environments = useEnvironmentsStore()
const toast = useToast()

const open = ref(false)
const missing = computed(() => source.missing)

// A send stopped by a name nothing answers opens the list where it can be filled in. The preview that
// lists the names may be a moment behind the address, so it is asked first.
watch(
  () => source.refusal,
  async (refusal) => {
    if (refusal?.code !== 'unknownVariable') return
    source.takeRefusal()
    await source.refreshPreview()
    open.value = missing.value.length > 0
  },
  { immediate: true }
)
const rows = computed(() =>
  missing.value.map((name) => ({
    name,
    label: `{{${name}}}`,
    place: missingPlace(source, name),
  }))
)

// Missing names are added to the active environment, for every collection.
const active = computed(() => environments.activeEnvironment)

const title = computed(() => {
  if (!active.value) return t('request.chooseEnvFirst')
  if (active.value.readonly) return t('request.envReadOnly')
  return undefined
})

const mayAdd = computed(() => Boolean(active.value && !active.value.readonly))

function add(names: string[]) {
  const envId = active.value?.id
  if (!envId) return
  if (mayAdd.value) {
    for (const name of names) {
      void environments.addVar(envId, name).catch((error) => {
        toast.show(t('request.createFailed', { error: describeFailure(error) }), 'error')
      })
    }
  }
  open.value = false
  environments.openSheet({ envId, varName: names[0] ?? '' })
}
</script>

<template>
  <Popover v-if="missing.length > 0" v-model:open="open">
    <PopoverTrigger as-child>
      <button
        type="button"
        class="var-mark"
        :class="{ open }"
        :title="t('counts.variablesMissing', missing.length)"
      >
        <Icon name="TriangleAlert" :size="14" />
      </button>
    </PopoverTrigger>
    <PopoverContent class="var-help" align="end" :side-offset="6">
      <span class="var-help-head">{{ t('request.missingHeader', { n: missing.length }) }}</span>

      <div v-for="one in rows" :key="one.name" class="var-help-row">
        <span class="var-help-who">
          <span class="var-help-name mono">{{ one.label }}</span>
          <span v-if="one.place" class="var-help-where">{{ one.place }}</span>
        </span>
        <button
          type="button"
          class="var-help-add"
          :disabled="!mayAdd"
          :title="title"
          @click="add([one.name])"
        >
          {{ t('request.createVar') }}
        </button>
      </div>

      <span class="var-help-note">{{ t('request.missingNote') }}</span>

      <template v-if="missing.length > 1">
        <span class="var-help-line"></span>
        <button
          type="button"
          class="var-help-all"
          :disabled="!mayAdd"
          :title="title"
          @click="add(missing)"
        >
          {{ t('request.createVarAll', { n: missing.length }) }}
        </button>
      </template>
    </PopoverContent>
  </Popover>
</template>

<style scoped>
@reference "../../style.css";

.var-mark {
  @apply flex-none inline-flex items-center justify-center w-6 h-6 rounded-md cursor-pointer
         border-0 bg-transparent;
  margin: 0 0.5rem;
  color: var(--red-text);
  --wails-draggable: no-drag;
}

.var-mark:hover,
.var-mark.open {
  background: var(--red-soft);
}
</style>
