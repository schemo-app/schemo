<script setup lang="ts">
import { computed, defineAsyncComponent } from 'vue'
import { t } from '../../i18n'
import { focusUrlField, saveRequest } from '../../lib/intents'
import { answerNewer, answerUnsaved, leavePending, newerPending } from '../../stores/content'
import { useCookiesStore } from '../../stores/cookies'
import { useEnvironmentsStore } from '../../stores/environments'
import { useSearchStore } from '../../stores/search'
import { useTabsStore } from '../../stores/tabs'
import { useWorkspacesStore } from '../../stores/workspaces'
import { useAccount } from '../../composables/useAccount'
import SearchPalette from '../search/SearchPalette.vue'
import UnsavedDialog from '../ui/UnsavedDialog.vue'
import McpConfirmSheet from '../settings/McpConfirmSheet.vue'
import UnpublishDialog from '../cloud/UnpublishDialog.vue'
import ImportDialog from '../transfer/ImportDialog.vue'
import ExportDialog from '../transfer/ExportDialog.vue'
import SpecDialog from '../transfer/SpecDialog.vue'

// Sheets that only mount once asked for load with their first opening, not with the window.
const EnvironmentsSheet = defineAsyncComponent(() => import('../environments/EnvironmentsSheet.vue'))
const WorkspacesSheet = defineAsyncComponent(() => import('../workspaces/WorkspacesSheet.vue'))
const CookiesSheet = defineAsyncComponent(() => import('../cookies/CookiesSheet.vue'))
const SignInModal = defineAsyncComponent(() => import('../cloud/SignInModal.vue'))
const SignOutSheet = defineAsyncComponent(() => import('../cloud/SignOutSheet.vue'))

// Every sheet and dialog the main window can raise over itself, each opened by its own store.
const environments = useEnvironmentsStore()
const search = useSearchStore()
const workspaces = useWorkspacesStore()
const cookies = useCookiesStore()
const { state: accountState, signInOpen, signOutOpen, beginSignIn, cancelSignIn, closeSignIn } = useAccount()
const account = computed(() => accountState.value?.account ?? null)

function closeEnvironments() {
  environments.closeSheet()
  focusUrlField()
}

// Saving from the leave question saves where the request is edited: the question goes away, the
// tab comes forward and its own save flow runs, which may still ask where a draft should go.
async function answerLeave(action: 'save' | 'discard' | 'cancel') {
  const pending = leavePending.value
  if (action === 'save' && pending?.draft) {
    await answerUnsaved('cancel')
    await useTabsStore().activate(pending.tabId)
    void saveRequest.trigger()
    return
  }
  await answerUnsaved(action)
}
</script>

<template>
  <EnvironmentsSheet v-if="environments.sheetOpen" @close="closeEnvironments" />
  <SearchPalette :open="search.open" @close="search.close()" />
  <WorkspacesSheet v-if="workspaces.sheetOpen" @close="workspaces.closeSheet()" />
  <CookiesSheet v-if="cookies.sheetOpen" @close="cookies.closeSheet()" />

  <SignInModal
    v-if="signInOpen"
    :server="account?.server ?? ''"
    @begin="beginSignIn"
    @cancel="cancelSignIn"
    @close="closeSignIn()"
  />
  <SignOutSheet v-if="signOutOpen" />
  <McpConfirmSheet />
  <UnpublishDialog />
  <ImportDialog />
  <ExportDialog />
  <SpecDialog />
  <UnsavedDialog
    :open="leavePending !== null"
    :title="t(leavePending?.draft ? 'collections.unsavedDraftTitle' : 'collections.unsavedTitle', { name: leavePending?.name })"
    :hint="t(leavePending?.draft ? 'collections.unsavedDraftHint' : 'collections.unsavedHint')"
    :save-label="t(leavePending?.draft ? 'collections.unsavedDraftSave' : 'common.save')"
    can-save
    @cancel="answerLeave('cancel')"
    @discard="answerLeave('discard')"
    @save="answerLeave('save')"
  />
  <UnsavedDialog
    :open="newerPending !== null"
    :title="t('collections.newerTitle', { name: newerPending?.name })"
    :hint="t('collections.newerHint')"
    :save-label="t('collections.newerReplace')"
    :discard-label="t('collections.newerReload')"
    can-save
    @cancel="answerNewer('cancel')"
    @discard="answerNewer('reload')"
    @save="answerNewer('replace')"
  />
</template>
