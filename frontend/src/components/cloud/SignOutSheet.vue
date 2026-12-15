<script setup lang="ts">
import { computed, ref } from 'vue'
import ChoiceCards from '../ui/ChoiceCards.vue'
import Confirm from '../ui/Confirm.vue'
import RadioMark from '../ui/RadioMark.vue'
import { useAccount } from '../../composables/useAccount'
import { useSyncStore } from '../../stores/sync'
import { t } from '../../i18n'

// Signing out asks whether this device keeps what it holds. Both windows open it, and it signs out
// itself, so the two cannot read the answer differently.
const sync = useSyncStore()
const { closeSignOut, signOut } = useAccount()

const wipe = ref(false)

const options = computed(() => [
  { value: 'keep', title: t('account.signOutSheetKeep'), note: t('account.signOutSheetKeepNote') },
  { value: 'wipe', title: t('account.signOutSheetWipe'), note: t('account.signOutSheetWipeNote') },
])

// The one line about what is still on this device, worded by which half of the choice is picked.
const pendingNote = computed(() => {
  if (!sync.waitingCount) return ''
  return wipe.value
    ? t('account.signOutSheetWipePending', { n: sync.waitingCount })
    : t('account.signOutSheetKeepPending', { n: sync.waitingCount })
})
</script>

<template>
  <Confirm
    :title="t('account.signOut')"
    :action="wipe ? t('account.signOutSheetDelete') : t('account.signOutSheetAction')"
    @close="closeSignOut()"
    @confirm="signOut(wipe)"
  >
    <ChoiceCards
      :model-value="wipe ? 'wipe' : 'keep'"
      :options
      :label="t('account.signOut')"
      @update:model-value="wipe = $event === 'wipe'"
    >
      <template #default="{ option, on }">
        <RadioMark :on />
        <span class="out-lines">
          <span class="out-option-title">{{ option.title }}</span>
          <span class="out-option-note">{{ option.note }}</span>
        </span>
      </template>
    </ChoiceCards>

    <p v-if="pendingNote" class="out-pending">{{ pendingNote }}</p>
  </Confirm>
</template>

<style scoped>
@reference "../../style.css";

.out-lines {
  @apply flex flex-col gap-0.75;
}

.out-option-title {
  @apply text-14 text-text;
}

.out-option-note {
  @apply text-12 text-text-tertiary;
  line-height: 1.45;
}

.out-pending {
  @apply m-0 text-13 rounded-lg;
  padding: 0.5625rem 0.6875rem;
  line-height: 1.5;
  color: var(--warn-band-ink);
  background: var(--warn-band);
}

</style>
