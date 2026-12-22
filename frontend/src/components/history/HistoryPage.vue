<script setup lang="ts">
import { watch } from 'vue'
import { t } from '../../i18n'
import { ORIGIN_ICONS, originOf, originText } from '../../lib/recordSource'
import { tabKeyOf } from '../../lib/recordTabs'
import { useRecordsStore } from '../../stores/records'
import { useRecordFilter } from '../../composables/useRecordFilter'
import { useHistorySession } from '../../composables/useHistorySession'
import { useRecordSenders } from '../../composables/useRecordSenders'
import Icon from '../ui/Icon.vue'
import HistoryCaptureBar from './HistoryCaptureBar.vue'
import HistoryToolbar from './HistoryToolbar.vue'
import RecordList from './RecordList.vue'

// Every request the workspace sent: the toolbar filters it, and the capture bar is over it while a
// browser records. The filters live in the store, so the sidebar reads the same ones.
const records = useRecordsStore()
const { shown: showSender, senderName } = useRecordSenders()

const { errorCount, slowCount, rows, groups, toggleRepeat, collapseRepeats } = useRecordFilter({
  records: () => records.records,
  query: () => records.historyQuery,
  errorsOnly: () => records.historyErrorsOnly,
  slowOnly: () => records.historySlowOnly,
  keep: (record) =>
    (records.historySource === 'all' || originOf(record) === records.historySource) &&
    (!records.sessionFilter || tabKeyOf(record) === records.sessionFilter),
})

watch(() => records.workspaceId, collapseRepeats)

// A browser tab that closed with nothing recorded has no chip to take its filter off by.
const { group: sessionGroup } = useHistorySession()
watch(sessionGroup, (group) => {
  if (!group) records.clearSession()
}, { immediate: true })
</script>

<template>
  <div class="history-page">
    <HistoryToolbar :shown="rows.map((record) => record.id)" :error-count :slow-count />
    <HistoryCaptureBar />
    <RecordList
      v-model:query="records.historyQuery"
      :groups
      :sender-of="showSender ? senderName : null"
      :empty="records.records.length ? t('common.noFilterMatches') : t('history.empty')"
      :filters="[records.historyQuery, records.historySource, records.sessionFilter, records.historyErrorsOnly, records.historySlowOnly]"
      @toggle="toggleRepeat"
    >
      <template #source="{ record }">
        <span class="flex" :title="originText(record)">
          <Icon :name="ORIGIN_ICONS[originOf(record)]" :size="14" />
          <span class="sr-only">{{ originText(record) }}</span>
        </span>
      </template>
    </RecordList>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.history-page {
  @apply flex-1 min-h-0 flex flex-col;
}
</style>
