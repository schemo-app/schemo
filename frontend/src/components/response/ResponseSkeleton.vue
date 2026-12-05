<script setup lang="ts">
import { TabsRoot } from 'reka-ui'
import TabsList from '../ui/TabsList.vue'
import TabsTrigger from '../ui/TabsTrigger.vue'
import TabText from '../ui/TabText.vue'
import { t } from '../../i18n'

// The answer's frame while it is on the way. The head is the viewer's own: the tabs an answer to a
// request sent from here always has, in the viewer's order, with the meta and tools still to come. The
// body's kind (a tree, text, an image) is not known yet, so its lines take no particular shape.
const TABS = ['body', 'headers', 'cookies', 'timings', 'scripts'] as const
const LINES = [22, 58, 34, 46, 28, 52]
</script>

<template>
  <div class="resp-skeleton" :title="t('response.waiting')">
    <TabsRoot model-value="body">
      <div class="skeleton-head">
        <TabsList class="skeleton-strip">
          <TabsTrigger v-for="tab in TABS" :key="tab" :value="tab" disabled>
            <!-- Headers always come with a count; room is kept for it so the tabs after it stay put. -->
            <TabText>
              {{ t(`response.tabs.${tab}`) }}
              <span v-if="tab === 'headers'" class="sk skeleton-count"></span>
            </TabText>
          </TabsTrigger>
        </TabsList>
        <span class="skeleton-meta">
          <span class="sk skeleton-status"></span>
          <span class="sk skeleton-num"></span>
          <span class="sk skeleton-num"></span>
        </span>
        <span class="skeleton-div"></span>
        <span class="skeleton-tools">
          <span v-for="tool in 3" :key="tool" class="sk skeleton-tool"></span>
        </span>
      </div>
    </TabsRoot>

    <div class="skeleton-body">
      <span v-for="(width, index) in LINES" :key="index" class="sk skeleton-line" :style="{ width: `${width}%` }"></span>
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.resp-skeleton {
  @apply flex flex-col min-h-0 overflow-hidden;
}

/* The viewer's tabs row and answer bar, measure for measure. */
.skeleton-head {
  @apply flex items-stretch flex-none gap-0.5;
  box-sizing: content-box;
  height: 2.625rem;
  padding: 0 0.75rem;
}

.skeleton-strip {
  @apply min-w-0;
  flex: 1 1 auto;
  overflow: hidden;
}

.skeleton-strip :deep(.reading-tab) {
  cursor: default;
}

.skeleton-count {
  display: inline-block;
  width: 0.9375rem;
  height: 0.5rem;
  vertical-align: middle;
  border-radius: 0.25rem;
}

.skeleton-meta {
  @apply flex flex-none items-center self-center;
  gap: 0.625rem;
  padding-inline-start: 0.5rem;
}

.skeleton-status {
  width: 4.25rem;
  height: 1.375rem;
  border-radius: 0.375rem;
}

.skeleton-num {
  width: 2.75rem;
  height: 0.625rem;
  border-radius: 0.3125rem;
}

.skeleton-div {
  @apply flex-none self-center;
  width: 1px;
  height: 1.125rem;
  margin: 0 0.3125rem 0 0.625rem;
  background: var(--border);
}

.skeleton-tools {
  @apply flex flex-none items-center self-center;
  gap: 2px;
}

.skeleton-tool {
  width: 1.75rem;
  height: 1.75rem;
  border-radius: 0.4375rem;
}

.skeleton-body {
  @apply flex flex-col;
  gap: 0.75rem;
  padding: 1.125rem 1.25rem;
}

.skeleton-line {
  height: 0.625rem;
  border-radius: 0.3125rem;
}
</style>
