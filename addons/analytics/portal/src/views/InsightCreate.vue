<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { computed, ref, watch } from 'vue'
import { NAME_PATTERN, newSavedInsight, parseEvents, type AnalyticsSource, type InsightType } from '../addon'
import { errorMessage, type AnalyticsAPI } from '../api'
import type { AnalyticsContext } from '../context'
import { routePath } from '../routes'

const props = defineProps<{
  api: AnalyticsAPI
  ctx: AnalyticsContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const { items: sources } = useWatchedCollection<AnalyticsSource>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.watchSources(),
}))

const sourceOptions = computed(() => sources.value.map(s => ({ value: s.metadata.name, label: `${s.spec?.displayName || s.metadata.name} (${s.spec?.provider || 'mock'})` })))
const typeOptions = [
  { value: 'trend', label: 'Trend' },
  { value: 'funnel', label: 'Funnel' },
  { value: 'retention', label: 'Retention' },
]

const name = ref('')
const displayName = ref('')
const sourceRef = ref('')
const insightType = ref<InsightType>('trend')
const eventsText = ref('active_user')
const rangeDays = ref(14)
const breakdownBy = ref('')
const featureFlagKey = ref('')
const errors = ref<Record<string, string>>({})
const formError = ref('')
const submitting = ref(false)

watch(
  sources,
  list => {
    if (!sourceRef.value && list.length > 0) {
      sourceRef.value = list[0].metadata.name
    }
  },
  { immediate: true },
)

function validate(): boolean {
  const e: Record<string, string> = {}
  if (!NAME_PATTERN.test(name.value) || name.value.length > 63) {
    e.name = 'Lowercase letters, digits, and dashes only.'
  }
  if (!sourceRef.value) {
    e.sourceRef = 'Select an AnalyticsSource.'
  }
  if (parseEvents(eventsText.value).length === 0) {
    e.events = 'Enter at least one event name.'
  }
  if (!(rangeDays.value >= 1 && rangeDays.value <= 365)) {
    e.rangeDays = '1 to 365 days.'
  }
  errors.value = e
  return Object.keys(e).length === 0
}

async function submit() {
  formError.value = ''
  if (!validate()) return
  submitting.value = true
  try {
    await props.api.createInsight(
      newSavedInsight(name.value, {
        sourceRef: sourceRef.value,
        displayName: displayName.value.trim() || undefined,
        insightType: insightType.value,
        events: parseEvents(eventsText.value),
        rangeDays: rangeDays.value,
        breakdownBy: breakdownBy.value.trim() || undefined,
        featureFlagKey: featureFlagKey.value.trim() || undefined,
      }),
    )
    props.go(routePath({ page: 'insight-detail', name: name.value }), undefined, { replace: true })
  } catch (e) {
    formError.value = isKubeAlreadyExists(e) ? `An insight named ${name.value} already exists.` : errorMessage(e)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <section class="k-create-page">
    <header class="k-create-header">
      <h2 class="k-create-title">New saved insight</h2>
      <p class="k-create-description">Define a recurring trend, funnel, or retention query. The reconciler snapshots results into Postgres on each poll interval.</p>
    </header>
    <form class="k-create-surface" :aria-busy="submitting" novalidate @submit.prevent="submit">
      <div class="k-create-body">
        <div class="k-create-fields">
          <div class="an-field">
            <label class="an-field-label" for="ins-name">Name</label>
            <input id="ins-name" v-model="name" class="k-input" placeholder="signup-funnel" autocomplete="off" required />
            <span v-if="errors.name" class="an-field-error" role="alert">{{ errors.name }}</span>
          </div>

          <div class="an-field">
            <label class="an-field-label" for="ins-display">Display name</label>
            <input id="ins-display" v-model="displayName" class="k-input" placeholder="Signup Funnel" autocomplete="off" />
          </div>

          <div class="an-field">
            <label class="an-field-label" for="ins-source">Analytics source</label>
            <FormSelect id="ins-source" v-model="sourceRef" :options="sourceOptions" placeholder="Select a source…" />
            <span v-if="errors.sourceRef" class="an-field-error" role="alert">{{ errors.sourceRef }}</span>
          </div>

          <div class="an-field">
            <label class="an-field-label" for="ins-type">Insight type</label>
            <FormSelect id="ins-type" v-model="insightType" :options="typeOptions" />
          </div>

          <div class="an-field">
            <label class="an-field-label" for="ins-events">Events (comma-separated)</label>
            <textarea id="ins-events" v-model="eventsText" class="k-input" rows="2" placeholder="signed_up, connected_source, created_insight" />
            <span v-if="errors.events" class="an-field-error" role="alert">{{ errors.events }}</span>
          </div>

          <div class="an-field">
            <label class="an-field-label" for="ins-range">Lookback window (days)</label>
            <input id="ins-range" v-model.number="rangeDays" class="k-input" type="number" min="1" max="365" />
            <span v-if="errors.rangeDays" class="an-field-error" role="alert">{{ errors.rangeDays }}</span>
          </div>

          <div class="an-field">
            <label class="an-field-label" for="ins-breakdown">Breakdown property (optional)</label>
            <input id="ins-breakdown" v-model="breakdownBy" class="k-input" placeholder="platform" autocomplete="off" />
          </div>

          <div class="an-field">
            <label class="an-field-label" for="ins-flag">Feature flag key (optional)</label>
            <input id="ins-flag" v-model="featureFlagKey" class="k-input" placeholder="guided-onboarding-v2" autocomplete="off" />
          </div>

          <InlineNotification v-if="formError" tone="error" :message="formError" />
        </div>
      </div>
      <div class="k-create-actions">
        <a class="k-btn k-btn--ghost" :href="href('insights')" @click="go('insights', $event)">Cancel</a>
        <button class="k-btn k-btn--primary" type="submit" :disabled="submitting">{{ submitting ? 'Creating…' : 'Create insight' }}</button>
      </div>
    </form>
  </section>
</template>
