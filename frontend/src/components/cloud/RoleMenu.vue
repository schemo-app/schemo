<script setup lang="ts">
import { computed } from 'vue'
import {
  DropdownMenuItemIndicator,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuRoot,
  DropdownMenuTrigger,
} from 'reka-ui'
import type { Role } from '../../../bindings/schemo/internal/domain'
import Icon from '../ui/Icon.vue'
import DropdownMenuContent from '../ui/DropdownMenuContent.vue'
import DropdownMenuSeparator from '../ui/DropdownMenuSeparator.vue'
import { roleAbout, roleLabel } from '../../lib/roles'

// A person's role as a button that opens the roles with what each allows, and under them what can be
// done to the person. Without roles to offer it is the role written out, in the same column.
const { roles = [], roleId, roleName, disabled = false } = defineProps<{
  roles?: Role[]
  roleId: string
  roleName: string
  disabled?: boolean
}>()

defineEmits<{ (e: 'pick', roleId: string): void }>()
defineSlots<{ actions?: () => unknown }>()

const current = computed(() => roles.find((role) => role.id === roleId))
const about = computed(() => roleAbout(roleName, current.value?.description))
</script>

<template>
  <DropdownMenuRoot v-if="roles.length || $slots.actions">
    <DropdownMenuTrigger as-child>
      <button type="button" class="role-button" :title="about" :disabled>
        <span class="cap-line">{{ roleLabel(roleName) }}</span>
        <Icon name="ChevronDown" :size="12" class="caret" />
      </button>
    </DropdownMenuTrigger>
    <DropdownMenuContent align="end" class="role-menu">
      <DropdownMenuRadioGroup :model-value="roleId">
        <DropdownMenuRadioItem
          v-for="role in roles"
          :key="role.id"
          :value="role.id"
          class="menu-item role-option"
          @select="$emit('pick', role.id)"
        >
          <span class="check"><DropdownMenuItemIndicator><Icon name="Check" :size="12" /></DropdownMenuItemIndicator></span>
          <span class="role-text">
            <span class="role-name">{{ roleLabel(role.name) }}</span>
            <span class="role-about">{{ roleAbout(role.name, role.description) }}</span>
          </span>
        </DropdownMenuRadioItem>
      </DropdownMenuRadioGroup>
      <template v-if="$slots.actions">
        <DropdownMenuSeparator v-if="roles.length" />
        <slot name="actions" />
      </template>
    </DropdownMenuContent>
  </DropdownMenuRoot>
  <span v-else class="role-text-only" :title="about">{{ roleLabel(roleName) }}</span>
</template>

<style scoped>
@reference "../../style.css";

.role-button,
.role-text-only {
  @apply flex-none flex items-center h-7 text-13;
  width: 8.5rem;
  padding: 0 0.5rem 0 0.625rem;
}

.role-button {
  @apply justify-between gap-1.5 rounded-[0.4375rem] border-0 bg-transparent text-text text-start cursor-pointer;
  font: inherit;
}

.role-button:hover,
.role-button[data-state='open'] {
  @apply bg-bg-hover;
}

.role-button:disabled {
  @apply opacity-50 cursor-default;
}

.role-text-only {
  @apply text-text-secondary;
}

.caret {
  @apply flex-none text-text-tertiary;
}

.check {
  @apply flex-none flex items-center text-text-secondary;
  width: 0.8125rem;
  height: 1.125rem;
}

.role-text {
  @apply flex-1 min-w-0 flex flex-col gap-0.5;
}

.role-name {
  @apply font-medium;
}

.role-about {
  @apply text-12 text-text-tertiary;
  line-height: 1.4;
}
</style>
