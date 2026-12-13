<script setup lang="ts">
import { computed, onMounted, watch } from 'vue'
import AccountPlan from './AccountPlan.vue'
import AccountSignIn from './AccountSignIn.vue'
import AccountSync from './AccountSync.vue'
import DeleteAccountSheet from '../cloud/DeleteAccountSheet.vue'
import SettingsRow from './SettingsRow.vue'
import SettingsSection from './SettingsSection.vue'
import Button from '../ui/Button.vue'
import Icon from '../ui/Icon.vue'
import { useAccount } from '../../composables/useAccount'
import { usePlan } from '../../composables/usePlan'
import { formatDate, t } from '../../i18n'
import { metaLine } from '../../lib/format'

const {
  state,
  sessions,
  failure,
  signOutOpen,
  openSignOut,
  deleteOpen,
  openDelete,
  closeDelete,
  openPanel,
  loadAccount,
  loadSessions,
  checkServer,
} = useAccount()
const { loadPlan } = usePlan()

const account = computed(() => state.value?.account ?? null)
const signedIn = computed(() => state.value?.signedIn === true)

// The mark on the card: the initials of a name, or the first letter of the address when nobody
// gave one.
const initials = computed(() => {
  const name = (account.value?.name ?? '').trim()
  if (name) {
    return name
      .split(/\s+/)
      .slice(0, 2)
      .map((word) => word[0]?.toUpperCase() ?? '')
      .join('')
  }
  return (account.value?.email ?? '').slice(0, 1).toUpperCase()
})

onMounted(async () => {
  await checkServer()
  if (signedIn.value) void loadSessions()
  void loadPlan()
})

// A failed read says nothing here; the sync line reports the server being away.
const devicesLine = computed(() => {
  const others = sessions.value.filter((one) => !one.isCurrent)
  if (!others.length) return t('account.devicesEmpty')
  return others
    .map((one) => metaLine(one.device.name || one.device.platform, when(one.createdAt)))
    .join(', ')
})

/** When a device signed in, in the words the language writes dates with. */
function when(value: string): string {
  const at = new Date(value)
  if (Number.isNaN(at.getTime())) return ''
  return formatDate(at, { day: 'numeric', month: 'long' })
}

// The device list is the server's, so it is read whenever an account arrives and cleared on sign-out.
watch(signedIn, (here) => {
  if (here) void loadSessions()
})

watch(signOutOpen, (leaving) => {
  if (leaving) return
  void loadAccount()
  void loadSessions()
})
</script>

<template>
  <div class="pane">
    <template v-if="!signedIn">
      <AccountSignIn />
    </template>

    <template v-else>
      <!-- Who is here, what the account is called, and the way to the panel: billing, seats and
           devices are its business, and the app opens it rather than redrawing it. -->
      <div class="who-card">
        <span class="mark">{{ initials }}</span>
        <span class="who">
          <span class="who-name">{{ account?.name || account?.email }}</span>
          <span v-if="account?.name" class="who-line">{{ account?.email }}</span>
        </span>
        <Button variant="outline" size="field" @click="openPanel()">
          {{ t('account.panel') }}
          <Icon name="ArrowUpRight" :size="10" :stroke-width="2.2" />
        </Button>
      </div>

      <AccountSync />

      <AccountPlan />

      <SettingsSection :label="t('account.entry')">
        <SettingsRow
          v-if="state?.sessionOnly"
          :title="t('account.sessionOnly')"
          :note="t('account.sessionOnlyNote')"
        />
        <SettingsRow :title="t('account.otherDevices')" :note="devicesLine">
          <Button variant="outline" size="field" @click="openPanel()">
            {{ t('account.sessions') }}
            <Icon name="ArrowUpRight" :size="10" :stroke-width="2.2" />
          </Button>
        </SettingsRow>
        <SettingsRow :title="t('account.signOut')" :note="t('account.signOutNote')">
          <Button variant="outline" size="field" @click="openSignOut()">
            {{ t('account.signOutAction') }}
          </Button>
        </SettingsRow>
        <!-- The account's own end, which is not this device's: the row is last and the note says
             what it takes, because everything above it is the reversible way out. -->
        <SettingsRow :title="t('account.delete')" :note="t('account.deleteNote')" alarm>
          <Button variant="danger" size="field" @click="openDelete()">
            {{ t('account.deleteAction') }}
          </Button>
        </SettingsRow>
      </SettingsSection>
    </template>

    <DeleteAccountSheet v-if="deleteOpen" @close="closeDelete()" />

    <p v-if="failure" class="bad">{{ failure }}</p>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.pane {
  @apply flex flex-col;
  gap: 1.125rem;
}

.bad {
  @apply m-0 text-13 text-red;
}

.who-card {
  @apply flex items-center gap-3.5 border border-border rounded-[0.625rem];
  padding: 1rem;
}

.mark {
  @apply flex-none inline-flex items-center justify-center rounded-full text-15 font-semibold;
  width: 2.75rem;
  height: 2.75rem;
  background: var(--accent-soft);
  color: var(--accent-ink);
}

.who {
  @apply flex-1 min-w-0 flex flex-col;
  gap: 0.1875rem;
}

.who-name {
  @apply text-15 font-semibold truncate;
}

.who-line {
  @apply text-12 text-text-tertiary truncate;
}
</style>
