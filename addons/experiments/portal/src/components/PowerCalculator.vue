<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import { Calculator } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { estimateSampleSizeLocal, formatCount, pluralize, type SampleSizeEstimate } from '../addon'

const props = withDefaults(
  defineProps<{
    compact?: boolean
    initialBaselinePct?: number
    initialMdePct?: number
    initialConfidence?: number
    initialVariants?: number
    initialAllocationPct?: number
  }>(),
  {
    compact: false,
    initialBaselinePct: 12,
    initialMdePct: 10,
    initialConfidence: 0.95,
    initialVariants: 2,
    initialAllocationPct: 100,
  },
)

const emit = defineEmits<{
  apply: [estimate: SampleSizeEstimate]
}>()

const baselinePct = ref(props.initialBaselinePct)
const mdePct = ref(props.initialMdePct)
const confidenceStr = ref(String(props.initialConfidence))
const powerStr = ref('0.80')
const numVariants = ref(props.initialVariants)
const dailyTraffic = ref(1200)
const allocationPct = ref(props.initialAllocationPct)

watch(
  () => props.initialVariants,
  v => {
    if (v && v >= 2) numVariants.value = v
  },
)
watch(
  () => props.initialAllocationPct,
  v => {
    if (v && v >= 1) allocationPct.value = v
  },
)
watch(
  () => props.initialConfidence,
  v => {
    if (v) confidenceStr.value = v.toFixed(2)
  },
)

const confidenceOptions: FormSelectOption[] = [
  { value: '0.90', label: '90% (α = 0.10)' },
  { value: '0.95', label: '95% (α = 0.05)' },
  { value: '0.99', label: '99% (α = 0.01)' },
]

const powerOptions: FormSelectOption[] = [
  { value: '0.80', label: '80% (Standard)' },
  { value: '0.90', label: '90% (High Power)' },
  { value: '0.95', label: '95% (Strict)' },
]

const estimate = computed(() =>
  estimateSampleSizeLocal({
    baselineRatePct: Number(baselinePct.value) || 10,
    mdeRelativePct: Number(mdePct.value) || 10,
    confidenceLevel: Number(confidenceStr.value) || 0.95,
    power: Number(powerStr.value) || 0.8,
    numVariants: Number(numVariants.value) || 2,
    dailyTraffic: Number(dailyTraffic.value) || 0,
    allocationPct: Number(allocationPct.value) || 100,
  }),
)

// Sensitivity curve across MDE values (5%, 8%, 10%, 15%, 20%, 30%)
const sensitivityPoints = computed(() => {
  const mdes = [5, 8, 10, 15, 20, 30]
  return mdes.map(m => ({
    mde: m,
    total: estimateSampleSizeLocal({
      baselineRatePct: Number(baselinePct.value) || 10,
      mdeRelativePct: m,
      confidenceLevel: Number(confidenceStr.value) || 0.95,
      power: Number(powerStr.value) || 0.8,
      numVariants: Number(numVariants.value) || 2,
      allocationPct: Number(allocationPct.value) || 100,
    }).totalRequired,
  }))
})

const sensitivityCoords = computed(() => {
  const pts = sensitivityPoints.value
  const maxVal = Math.max(100, ...pts.map(p => p.total))
  return pts.map((p, idx) => ({
    ...p,
    x: 28 + (idx / (pts.length - 1)) * 344,
    y: 18 + (1 - p.total / maxVal) * 70,
  }))
})

const curvePolyline = computed(() =>
  sensitivityCoords.value.map(p => `${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(' '),
)
</script>

<template>
  <div class="xp-calc" :class="{ 'xp-calc--compact': compact }">
    <div class="xp-card-header">
      <div>
        <h2 class="xp-card-title">Power &amp; Sample Size Calculator</h2>
        <p class="xp-card-desc">Two-proportion frequentist sizing using pooled null and unpooled alternative variance.</p>
      </div>
      <div class="xp-actions">
        <button
          v-if="compact"
          type="button"
          class="k-btn k-btn--ghost"
          @click="emit('apply', estimate)"
        >
          Apply {{ formatCount(estimate.totalRequired) }} as target
        </button>
        <Calculator v-else :size="16" class="xp-muted-icon" />
      </div>
    </div>

    <div class="xp-calc-grid">
      <div class="xp-calc-inputs">
        <div class="xp-field-row">
          <div class="xp-field">
            <label class="xp-label" for="calc-base">Baseline Rate (%)</label>
            <input id="calc-base" v-model.number="baselinePct" type="number" step="0.5" min="0.5" max="95" class="k-input xp-tabular" />
          </div>
          <div class="xp-field">
            <label class="xp-label" for="calc-mde">Relative MDE (%)</label>
            <input id="calc-mde" v-model.number="mdePct" type="number" step="1" min="1" max="200" class="k-input xp-tabular" />
          </div>
        </div>

        <div class="xp-field-row">
          <div class="xp-field">
            <label class="xp-label">Confidence Level</label>
            <FormSelect v-model="confidenceStr" :options="confidenceOptions" />
          </div>
          <div class="xp-field">
            <label class="xp-label">Statistical Power</label>
            <FormSelect v-model="powerStr" :options="powerOptions" />
          </div>
        </div>

        <div class="xp-field-row">
          <div class="xp-field">
            <label class="xp-label" for="calc-vars">Variants</label>
            <input id="calc-vars" v-model.number="numVariants" type="number" min="2" max="10" class="k-input xp-tabular" />
          </div>
          <div class="xp-field">
            <label class="xp-label" for="calc-daily">Daily Traffic (users/day)</label>
            <input id="calc-daily" v-model.number="dailyTraffic" type="number" step="100" min="0" class="k-input xp-tabular" />
          </div>
        </div>
      </div>

      <div class="xp-calc-outputs">
        <div class="xp-calc-stat-row">
          <div class="xp-calc-stat">
            <span class="xp-kpi-label">Per Variant</span>
            <span class="xp-calc-val xp-tabular">{{ formatCount(estimate.requiredPerVariant) }}</span>
            <span class="xp-help">Target: {{ estimate.targetRatePct.toFixed(2) }}%</span>
          </div>
          <div class="xp-calc-stat">
            <span class="xp-kpi-label">Total Sample</span>
            <span class="xp-calc-val xp-calc-val--accent xp-tabular">{{ formatCount(estimate.totalRequired) }}</span>
            <span class="xp-help">{{ estimate.numVariants }} arms · +{{ estimate.mdeAbsolutePct.toFixed(2) }} pp</span>
          </div>
          <div class="xp-calc-stat">
            <span class="xp-kpi-label">Est. Duration</span>
            <span class="xp-calc-val xp-tabular">
              {{ estimate.estimatedDays ? `${estimate.estimatedDays} ${pluralize(estimate.estimatedDays, 'day')}` : '—' }}
            </span>
            <span class="xp-help">at {{ estimate.allocationPct }}% traffic</span>
          </div>
        </div>

        <div v-if="!compact" class="xp-calc-curve">
          <div class="xp-help" style="margin-bottom: 4px;">MDE vs Total Sample Sensitivity</div>
          <svg
            viewBox="0 0 400 112"
            class="xp-calc-svg"
            role="img"
            :aria-label="`MDE sensitivity curve: ${formatCount(estimate.totalRequired)} total exposures required at ${estimate.mdeRelativePct}% relative MDE across ${estimate.numVariants} variants`"
          >
            <line x1="28" y1="88" x2="372" y2="88" stroke="var(--color-border-default, #dfdeeb)" stroke-width="1" />
            <polyline fill="none" stroke="var(--color-accent, #6b48e8)" stroke-width="2" stroke-linejoin="round" :points="curvePolyline" />
            <g v-for="pt in sensitivityCoords" :key="pt.mde">
              <circle :cx="pt.x" :cy="pt.y" r="3" fill="var(--color-accent, #6b48e8)">
                <title>+{{ pt.mde }}% MDE → {{ formatCount(pt.total) }} total exposures</title>
              </circle>
              <text
                :x="pt.x"
                y="104"
                text-anchor="middle"
                font-size="10"
                fill="var(--color-text-muted, #60637b)"
              >
                +{{ pt.mde }}%
              </text>
            </g>
          </svg>
        </div>
      </div>
    </div>
  </div>
</template>
