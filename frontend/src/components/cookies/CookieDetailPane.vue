<script setup lang="ts">
import { computed } from 'vue'
import Button from '../ui/Button.vue'
import ManagerHeader from '../ui/ManagerHeader.vue'
import Segment from '../ui/Segment.vue'
import CookieTable from './CookieTable.vue'
import { useCookiesStore } from '../../stores/cookies'
import { useWorkspacesStore } from '../../stores/workspaces'
import { reachLabel } from '../../lib/responseCookies'
import { t } from '../../i18n'

// One domain of the jar, laid out like the other manager windows: whether responses may write to it,
// the cookies it holds, and at the foot the one thing that takes it all away again.
const emit = defineEmits<{ (e: 'danger'): void; (e: 'close'): void }>()

const cookies = useCookiesStore()
const workspaces = useWorkspacesStore()

const jarEmpty = computed(() => cookies.domains.length === 0)

// A domain asked for by the response's tab may hold nothing yet, and is still the one on screen.
const host = computed(() => reachLabel(cookies.current ?? { domain: cookies.domain, cookies: [] }))

const listTitle = computed(() => t('cookies.listLabel') + (cookies.rows.length ? ` · ${cookies.rows.length}` : ''))

const writes = computed(() => [
  { value: 'allowed', label: t('cookies.writesAllowed') },
  { value: 'blocked', label: t('cookies.writesBlocked') },
])

function pickWrites(value: string) {
  void cookies.setBlocked(value === 'blocked')
}
</script>

<template>
  <div class="pane">
    <!-- An empty jar still has the header: it holds the window's close button. The rail says where
         cookies come from. -->
    <ManagerHeader @close="emit('close')">
      <span v-if="jarEmpty" class="title">{{ t('cookies.title') }}</span>
      <span v-else class="title" :title="t('cookies.reachHint')">{{ host }}</span>
    </ManagerHeader>

    <template v-if="!jarEmpty">
      <div class="pane-body">
        <div class="field">
          <span class="field-label">{{ t('cookies.writesLabel') }}</span>
          <Segment
            class="writes"
            :options="writes"
            :value="cookies.blocked ? 'blocked' : 'allowed'"
            :disabled="!workspaces.canWrite"
            @pick="pickWrites"
          />
        </div>

        <div class="field">
          <span class="field-label">{{ listTitle }}</span>
          <CookieTable />
        </div>
      </div>

      <div class="foot">
        <span class="foot-note">{{ t('cookies.deleteNote') }}</span>
        <Button
          variant="danger"
          size="field"
          :disabled="!cookies.current || !workspaces.canWrite"
          @click="emit('danger')"
        >
          {{ t('cookies.deleteDomain') }}
        </Button>
      </div>
    </template>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.pane {
  @apply flex-1 min-w-0 flex flex-col min-h-0;
}

/* The header's own title, written here so the domain can carry the hint about its leading dot. */
.title {
  @apply min-w-0 overflow-hidden text-ellipsis whitespace-nowrap font-semibold text-14;
}

.pane-body {
  @apply flex-1 min-h-0 overflow-y-auto flex flex-col;
  gap: 22px;
  padding: 18px 24px 24px;
}

.field {
  @apply flex flex-col gap-2 min-w-0;
}

.field-label {
  @apply section-label;
}

.writes {
  @apply max-w-full;
  width: 260px;
}

.foot {
  @apply flex-none flex items-center gap-2;
  min-height: 44px;
  padding: 6px 8px 6px 24px;
  border-top: 1px solid var(--border);
}

.foot-note {
  @apply flex-1 min-w-0 text-12 text-text-tertiary;
  line-height: 1.5;
}
</style>
