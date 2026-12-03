<script setup lang="ts">
import { ref } from 'vue'
import TwoPaneSheet from '../ui/TwoPaneSheet.vue'
import CookieDangerSheet from './CookieDangerSheet.vue'
import CookieDetailPane from './CookieDetailPane.vue'
import CookieForm from './CookieForm.vue'
import CookieList from './CookieList.vue'
import { useCookiesStore } from '../../stores/cookies'
import { t } from '../../i18n'

const emit = defineEmits<{ (e: 'close'): void }>()

const cookies = useCookiesStore()

const confirming = ref(false)

async function confirmDanger() {
  confirming.value = false
  await cookies.removeDomain()
}

// Escape belongs to the innermost thing: the form first, and the sheet after it.
function cancelTop(): boolean {
  if (!cookies.editing) return false
  cookies.cancelEdit()
  return true
}
</script>

<template>
  <TwoPaneSheet :title="t('cookies.title')" :width="920" split-header :cancel-top="cancelTop" @close="emit('close')">
    <template #default>
      <!-- The rail stays beside the form, as in the other manager windows: picking a domain closes it. -->
      <CookieList @select="cookies.select($event)" @create="cookies.beginNew()" />

      <CookieForm
        v-if="cookies.editing"
        :key="cookies.editing.id || 'new'"
        :cookie="cookies.editing"
        @save="cookies.save($event)"
        @cancel="cookies.cancelEdit()"
        @close="emit('close')"
      />
      <CookieDetailPane v-else @danger="confirming = true" @close="emit('close')" />
    </template>

    <template #over>
      <CookieDangerSheet v-if="confirming" @close="confirming = false" @confirm="confirmDanger" />
    </template>
  </TwoPaneSheet>
</template>
