<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Browser } from '@wailsio/runtime'
import SettingsRow from './SettingsRow.vue'
import SettingsSection from './SettingsSection.vue'
import Segment from '../ui/Segment.vue'
import Button from '../ui/Button.vue'
import Spinner from '../ui/Spinner.vue'
import { useAccount } from '../../composables/useAccount'
import { t } from '../../i18n'
import { isComposing } from '../../lib/keys'

// The signed-out account pane: the sign-in, followed here while it waits for the browser, and the
// server it goes to.
const { state, busy, beginSignIn, cancelSignIn, checkAddress } = useAccount()

const account = computed(() => state.value?.account ?? null)

// The custom server is kept only by the sign-in click itself.
const custom = ref(false)
const chosen = ref('')

// What the sign-in will go to — nothing typed means the app's own server, which the sign-in reads
// as "nobody chose one" — and what the line beside the button names.
const target = computed(() => (custom.value && chosen.value ? chosen.value : ''))
// The row shows the account's own state: whatever server the account was last kept on becomes the
// chosen one, and a first visit has nothing to draw but the cloud.
watch(
  () => account.value?.server ?? '',
  (stored) => {
    custom.value = stored !== ''
    chosen.value = stored
  },
  { immediate: true }
)

const signingIn = computed(() => state.value?.waiting === true)
const code = computed(() => state.value?.challenge?.userCode ?? '')

const serverOptions = computed(() => [
  { value: 'cloud', label: t('account.out.cloud') },
  { value: 'custom', label: t('account.out.custom') },
])

function pickServer(value: string): void {
  custom.value = value === 'custom'
}

// The check is the discovery document's answer, worded by the catalogue when it is not there; the
// address itself is kept by the sign-in, not by the check.
const probing = ref(false)
// The answer is about the address it was asked for, so editing the address clears it.
const checked = ref<{ ok: boolean; text: string } | null>(null)

watch(chosen, () => {
  checked.value = null
})

async function probe(): Promise<void> {
  if (probing.value || signingIn.value || !chosen.value.trim()) return
  probing.value = true
  checked.value = null
  try {
    const refusal = await checkAddress(chosen.value)
    checked.value = { ok: refusal === '', text: refusal || t('account.out.checkOk') }
  } finally {
    probing.value = false
  }
}

function startSignIn(): void {
  void beginSignIn(target.value)
}

function openAgain(): void {
  const url = state.value?.challenge?.url
  if (url) void Browser.OpenURL(url)
}

function giveUp(): void {
  void cancelSignIn()
}
</script>

<template>
  <!-- The card the signed-out pane opens with: what the app is without an account, the one button
  that changes it, and, while a sign-in is in flight, the wait in its place, code and all, because the
  pane is where the sign-in is followed. -->
  <div class="out-card">
    <div v-if="!signingIn" class="out-intro">
      <span class="out-title">{{ t('account.out.title') }}</span>
      <span class="out-note">{{ t('account.out.note') }}</span>
    </div>
    <div v-else class="out-wait">
      <Spinner class="text-accent" />
      <span class="out-wait-text">
        <span class="out-wait-title">{{ t('account.out.waiting') }}</span>
        <span class="out-note">{{ t('account.out.waitingNote') }}</span>
      </span>
      <span v-if="code" class="out-code">
        <span class="out-code-value">{{ code }}</span>
      </span>
    </div>
    <div class="out-go">
      <template v-if="!signingIn">
        <Button variant="primary" size="field" :disabled="busy" @click="startSignIn()">
          {{ t('account.out.signIn') }}
        </Button>
      </template>
      <template v-else>
        <Button variant="outline" size="field" @click="openAgain()">
          {{ t('account.out.openAgain') }}
        </Button>
        <button type="button" class="out-link" @click="giveUp()">
          {{ t('account.out.cancel') }}
        </button>
      </template>
    </div>
  </div>

  <!-- Where the sign-in goes. A server of one's own is another deployment, and the check is
       the discovery document's answer rather than a promise the pane cannot keep. -->
  <SettingsSection :label="t('account.out.server')">
    <SettingsRow
      :title="t('account.out.serverWhere')"
      :note="custom ? t('account.out.customNote') : t('account.out.cloudNote')"
    >
      <Segment
        :value="custom ? 'custom' : 'cloud'"
        :options="serverOptions"
        :grow="false"
        :disabled="signingIn"
        @pick="pickServer"
      />
    </SettingsRow>
    <div v-if="custom" class="card-block addr">
      <div class="addr-row">
        <input
          v-model="chosen"
          class="addr-field"
          spellcheck="false"
          autocorrect="off"
          autocapitalize="off"
          :placeholder="t('account.out.addressHint')"
          @keydown.enter="!isComposing($event) && probe()"
        />
        <Button
          variant="outline"
          size="field"
          :disabled="probing || signingIn || !chosen.trim()"
          @click="probe()"
        >
          {{ probing ? t('account.out.checking') : t('account.out.check') }}
        </Button>
      </div>
      <span v-if="checked" class="answer" :class="checked.ok ? 'ok' : 'bad'">
        <span class="answer-dot"></span>
        <span class="answer-text">{{ checked.text }}</span>
      </span>
    </div>
  </SettingsSection>
</template>

<style scoped>
@reference "../../style.css";

.out-card {
  @apply flex flex-col items-start gap-4 border border-border rounded-[0.625rem];
  padding: 1.375rem;
}

.out-intro {
  @apply flex flex-col;
  gap: 0.3125rem;
  max-width: 32.5rem;
}

.out-title {
  @apply text-16 font-semibold;
}

.out-note {
  @apply text-13 text-text-secondary;
  line-height: 1.55;
  text-wrap: pretty;
}

.out-wait {
  @apply flex items-center w-full;
  gap: 1.125rem;
}

.out-wait-text {
  @apply flex-1 min-w-0 flex flex-col;
  gap: 0.25rem;
}

.out-wait-title {
  @apply text-15 font-semibold;
}

.out-code {
  @apply flex-none flex flex-col items-end;
  gap: 0.125rem;
}

.out-code-value {
  @apply text-20 font-bold tracking-[0.06em];
  font-variant-numeric: tabular-nums;
}

.out-go {
  @apply flex items-center gap-3;
}

.out-link {
  @apply border-0 bg-transparent text-13 text-text-secondary cursor-pointer;
  font-family: inherit;
  padding: 0.25rem 0;
}

.out-link:hover {
  @apply text-text;
}

.addr {
  @apply flex flex-col;
  gap: 0.5rem;
  padding: 0.625rem 1rem 0.75rem;
}

.addr-row {
  @apply flex items-center gap-2;
}

.answer {
  @apply inline-flex items-center gap-2 text-13 min-w-0;
}

.answer.ok {
  color: var(--green-text);
}

.answer.bad {
  color: var(--red-text);
}

.answer-dot {
  @apply flex-none rounded-full;
  width: 0.5rem;
  height: 0.5rem;
  background: currentColor;
}

.answer-text {
  @apply min-w-0 overflow-hidden text-ellipsis whitespace-nowrap;
}

.addr-field {
  @apply flex-1 min-w-0 h-7.5 px-2.5 border border-border-strong rounded-[0.3125rem] bg-bg-panel
         text-12 text-text;
  font-family: ui-monospace, 'SF Mono', 'Cascadia Code', Menlo, monospace;
}
</style>
