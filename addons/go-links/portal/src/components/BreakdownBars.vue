<script setup lang="ts">
import type { BreakdownItem } from '../addon'
import { pluralize } from '../format'

defineProps<{
  items: BreakdownItem[]
  emptyText?: string
}>()
</script>

<template>
  <p v-if="!items.length" class="gl-muted" style="margin: 0; font-size: 13px">
    {{ emptyText || 'No data in this window yet.' }}
  </p>
  <div v-else class="gl-bars">
    <div v-for="item in items" :key="item.label" class="gl-bar-row">
      <div class="gl-bar-meta">
        <span class="gl-bar-label" :title="item.label">{{ item.label }}</span>
        <span class="gl-bar-count">
          {{ pluralize(item.count, 'click') }} ({{ Math.round(item.percent) }}%)
        </span>
      </div>
      <div class="gl-bar-track">
        <div
          class="gl-bar-fill"
          :style="{ width: `${Math.max(4, Math.min(100, item.percent))}%` }"
        />
      </div>
    </div>
  </div>
</template>
