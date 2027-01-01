<script setup lang="ts">
import { computed } from 'vue'
import { formatARR, statusBadgeLabel, type CategoryImpact } from '../addon'

const props = defineProps<{
  byStatus: CategoryImpact[]
  byCategory: CategoryImpact[]
  activeStatus: string
  activeCategory: string
}>()

const emit = defineEmits<{
  'select-status': [status: string]
  'select-category': [category: string]
}>()

const maxStatusArr = computed(() => Math.max(1, ...props.byStatus.map(s => s.impactARRCents)))
const maxCatArr = computed(() => Math.max(1, ...props.byCategory.map(c => c.impactARRCents)))

const statusBarColor = (key: string): string => {
  if (key === 'shipped') return 'var(--color-success, #067246)'
  if (key === 'in-progress') return 'var(--color-accent, #6b48e8)'
  if (key === 'planned') return 'var(--color-warning, #8f5500)'
  return 'var(--addon-tint-sky, #0e6f9c)'
}

const catPalette = [
  'var(--color-accent, #6b48e8)',
  'var(--addon-tint-sky, #0e6f9c)',
  'var(--color-success, #067246)',
  'var(--color-warning, #8f5500)',
  'var(--color-text-secondary, #454866)',
]

const topCategories = computed(() => props.byCategory.slice(0, 5))
</script>

<template>
  <div v-if="byStatus.length || topCategories.length" class="fb-charts-grid">
    <section class="k-card fb-chart-card" aria-label="ARR impact by lifecycle stage">
      <div class="fb-chart-head">
        <h2 class="fb-chart-title">Impact by Stage</h2>
        <span class="fb-chart-sub">Click a stage to filter</span>
      </div>
      <div class="fb-bar-list">
        <button
          v-for="row in byStatus"
          :key="row.key"
          type="button"
          class="fb-bar-row"
          :class="{ 'fb-bar-row--active': activeStatus === row.key }"
          @click="emit('select-status', activeStatus === row.key ? '' : row.key)"
        >
          <span class="fb-bar-label">{{ statusBadgeLabel(row.key) }}</span>
          <svg class="fb-bar-svg" viewBox="0 0 200 10" preserveAspectRatio="none" aria-hidden="true">
            <rect x="0" y="0" width="200" height="10" rx="2" class="fb-bar-track" />
            <rect
              x="0"
              y="0"
              :width="Math.max(4, Math.round((row.impactARRCents / maxStatusArr) * 200))"
              height="10"
              rx="2"
              :fill="statusBarColor(row.key)"
            >
              <title>{{ statusBadgeLabel(row.key) }}: {{ formatARR(row.impactARRCents) }} across {{ row.requestCount }} requests</title>
            </rect>
          </svg>
          <span class="fb-bar-val fb-tabular">{{ formatARR(row.impactARRCents) }}</span>
          <span class="fb-bar-meta fb-tabular">{{ row.requestCount }} req</span>
        </button>
      </div>
    </section>

    <section class="k-card fb-chart-card" aria-label="Demand by product category">
      <div class="fb-chart-head">
        <h2 class="fb-chart-title">Demand by Category</h2>
        <span class="fb-chart-sub">ARR &amp; vote concentration</span>
      </div>
      <div class="fb-bar-list">
        <button
          v-for="(row, idx) in topCategories"
          :key="row.key"
          type="button"
          class="fb-bar-row"
          :class="{ 'fb-bar-row--active': activeCategory === row.key }"
          @click="emit('select-category', activeCategory === row.key ? '' : row.key)"
        >
          <span class="fb-bar-label">{{ row.key }}</span>
          <svg class="fb-bar-svg" viewBox="0 0 200 10" preserveAspectRatio="none" aria-hidden="true">
            <rect x="0" y="0" width="200" height="10" rx="2" class="fb-bar-track" />
            <rect
              x="0"
              y="0"
              :width="Math.max(4, Math.round((row.impactARRCents / maxCatArr) * 200))"
              height="10"
              rx="2"
              :fill="catPalette[idx % catPalette.length]"
            >
              <title>{{ row.key }}: {{ formatARR(row.impactARRCents) }} · {{ row.voteCount }} votes</title>
            </rect>
          </svg>
          <span class="fb-bar-val fb-tabular">{{ formatARR(row.impactARRCents) }}</span>
          <span class="fb-bar-meta fb-tabular">{{ row.voteCount }} v</span>
        </button>
      </div>
    </section>
  </div>
</template>
