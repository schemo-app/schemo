<script setup lang="ts">
import { computed } from 'vue'
import { avatarColor, initialOf } from '../../lib/people'

// One person in a team list: who, under it their address or what is happening to them, and the role
// at the right. Somebody who has not joined yet is drawn quiet, without the colour of a member.
const { label, email, sub = '', you = '', quiet = false } = defineProps<{
  label: string
  email: string
  sub?: string
  you?: string
  quiet?: boolean
}>()

const avatar = computed(() => (quiet ? undefined : { background: avatarColor(email) }))
</script>

<template>
  <div class="person">
    <span class="avatar" :class="{ quiet }" :style="avatar">{{ initialOf(label) }}</span>
    <span class="who">
      <span class="label" :class="{ quiet }" data-fit-title>{{ label }}<span v-if="you" class="you"> · {{ you }}</span></span>
      <span v-if="sub" class="sub" data-fit-title>{{ sub }}</span>
    </span>
    <slot />
  </div>
</template>

<style scoped>
@reference "../../style.css";

.person {
  @apply flex items-center gap-3;
  height: 3.25rem;
  padding: 0 0.625rem 0 0.75rem;
}

.person + .person {
  box-shadow: inset 0 1px 0 var(--line2);
}

.avatar {
  @apply flex-none flex items-center justify-center rounded-full text-white text-12 font-semibold;
  width: 1.75rem;
  height: 1.75rem;
}

.avatar.quiet {
  @apply text-text-tertiary;
  background: var(--chip);
}

.who {
  @apply flex-1 min-w-0 flex flex-col gap-px;
}

.label,
.sub {
  @apply whitespace-nowrap fade-end;
}

.label.quiet {
  @apply text-text-secondary;
}

.you,
.sub {
  @apply text-text-tertiary;
}

.sub {
  @apply text-12;
}
</style>
