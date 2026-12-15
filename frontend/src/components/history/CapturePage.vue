<script setup lang="ts">
import { computed, ref } from 'vue'
import { t } from '../../i18n'
import { tabKeyOf } from '../../lib/recordTabs'
import { useCaptureStore } from '../../stores/capture'
import { useRecordsStore } from '../../stores/records'
import { useCaptureStatus } from '../../composables/useCaptureStatus'
import { useRecordFilter } from '../../composables/useRecordFilter'
import CaptureHeader from './CaptureHeader.vue'
import CaptureIntro from './CaptureIntro.vue'
import CaptureRules from './CaptureRules.vue'
import RecordList from './RecordList.vue'
import TabFavicon from './TabFavicon.vue'

// What the browser extension caught, by tab: an introduction until a browser first connects, then
// the captured requests, narrowed by the header's filters and tab.
const records = useRecordsStore()
const capture = useCaptureStore()
const { status } = useCaptureStatus()

const selected = ref('')
const query = ref('')
const errorsOnly = ref(false)
const slowOnly = ref(false)

const { errorCount, slowCount, rows, groups, toggleRepeat } = useRecordFilter({
  records: () => records.browserRecords,
  query: () => query.value,
  errorsOnly: () => errorsOnly.value,
  slowOnly: () => slowOnly.value,
  keep: (record) => !selected.value || tabKeyOf(record) === selected.value,
  scopeOf: tabKeyOf,
})

const empty = computed(() => {
  if (errorsOnly.value || slowOnly.value) return t('common.noFilterMatches')
  return selected.value ? t('capture.noTabRequests') : t('capture.noSessions')
})
</script>

<template>
  <div class="capture-page">
    <CaptureIntro v-if="!capture.connected && !capture.sessions.length" :status />

    <template v-else>
      <CaptureHeader
        v-model:selected="selected"
        v-model:query="query"
        v-model:errors-only="errorsOnly"
        v-model:slow-only="slowOnly"
        :error-count
        :slow-count
        :count="rows.length"
      />
      <RecordList
        v-model:query="query"
        :groups
        :empty
        :filters="[selected, query, errorsOnly, slowOnly]"
        @toggle="toggleRepeat"
      >
        <template #source="{ record }">
          <span class="flex" :title="record.tabTitle || record.tabURL">
            <TabFavicon
              class="small"
              :src="record.favIconUrl"
              :label="record.tabTitle || record.tabURL || t('history.tab')"
              :tab-key="tabKeyOf(record)"
            />
          </span>
        </template>
      </RecordList>
      <CaptureRules />
    </template>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.capture-page {
  @apply flex-1 min-w-0 min-h-0 flex flex-col;
  container-type: inline-size;
}
</style>
