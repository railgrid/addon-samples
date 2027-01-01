<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { computed, ref } from 'vue'
import {
  CATEGORY_OPTIONS,
  NAME_PATTERN,
  SOURCE_TYPE_OPTIONS,
  newWatchSource,
  parseTags,
  type SourceCategory,
  type SourceType,
  type WatchSource,
} from '../addon'
import { errorMessage, type MarketRadarAPI } from '../api'
import { routePath } from '../routes'

const props = defineProps<{
  mode: 'create' | 'edit'
  name?: string
  api: MarketRadarAPI
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const existing = ref<WatchSource | null>(null)
const loadingExisting = ref(props.mode === 'edit')

const sourceName = ref(props.name ?? '')
const displayName = ref('')
const category = ref<SourceCategory>('competitor')
const sourceType = ref<SourceType>('rss')
const url = ref('')
const pollIntervalMinutes = ref(60)
const tagsText = ref('')
const errors = ref<Record<string, string>>({})
const formError = ref('')
const submitting = ref(false)

if (props.mode === 'edit' && props.name) {
  void (async () => {
    try {
      const src = await props.api.getSource(props.name!)
      existing.value = src
      sourceName.value = src.metadata.name
      displayName.value = src.spec?.displayName ?? ''
      category.value = (src.spec?.category as SourceCategory) ?? 'competitor'
      sourceType.value = (src.spec?.sourceType as SourceType) ?? 'rss'
      url.value = src.spec?.url ?? ''
      pollIntervalMinutes.value = src.spec?.pollIntervalMinutes ?? 60
      tagsText.value = (src.spec?.tags ?? []).join(', ')
    } catch (e) {
      formError.value = errorMessage(e)
    } finally {
      loadingExisting.value = false
    }
  })()
}

const requiresUrl = computed(() => sourceType.value !== 'mock')
const cancelPath = computed(() =>
  props.mode === 'edit' && props.name ? routePath({ page: 'detail', name: props.name }) : 'sources',
)

function validate(): boolean {
  const e: Record<string, string> = {}
  if (props.mode === 'create' && (!NAME_PATTERN.test(sourceName.value) || sourceName.value.length > 63)) {
    e.name = 'Lowercase letters, digits, and dashes, starting and ending with a letter or digit.'
  }
  if (!displayName.value.trim()) {
    e.displayName = 'Display name is required.'
  }
  if (requiresUrl.value && !/^https?:\/\/\S+/.test(url.value.trim())) {
    e.url = 'Enter a valid http:// or https:// URL.'
  }
  if (!(pollIntervalMinutes.value >= 15 && pollIntervalMinutes.value <= 10080)) {
    e.pollIntervalMinutes = 'Must be between 15 and 10080 minutes.'
  }
  errors.value = e
  return Object.keys(e).length === 0
}

async function submit() {
  formError.value = ''
  if (!validate()) return
  submitting.value = true
  try {
    const tags = parseTags(tagsText.value)
    if (props.mode === 'create') {
      const obj = newWatchSource(sourceName.value, {
        displayName: displayName.value,
        category: category.value,
        sourceType: sourceType.value,
        url: url.value,
        pollIntervalMinutes: pollIntervalMinutes.value,
        tags,
      })
      await props.api.createSource(obj)
      toast('ok', `Watch source ${sourceName.value} created.`)
      props.go(routePath({ page: 'detail', name: sourceName.value }), undefined, { replace: true })
    } else if (existing.value) {
      const updated: WatchSource = {
        ...existing.value,
        spec: {
          displayName: displayName.value.trim(),
          category: category.value,
          sourceType: sourceType.value,
          ...(url.value.trim() ? { url: url.value.trim() } : {}),
          pollIntervalMinutes: pollIntervalMinutes.value,
          ...(tags.length ? { tags } : {}),
        },
      }
      await props.api.updateSource(updated)
      toast('ok', `Watch source ${sourceName.value} updated.`)
      props.go(routePath({ page: 'detail', name: sourceName.value }), undefined, { replace: true })
    }
  } catch (e) {
    formError.value =
      props.mode === 'create' && isKubeAlreadyExists(e)
        ? `A WatchSource named ${sourceName.value} already exists.`
        : errorMessage(e)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <ResourceBackLink :href="href(cancelPath) ?? ''" @back="go(cancelPath, $event)">
    {{ mode === 'edit' ? name : 'Watch Sources' }}
  </ResourceBackLink>
  <section class="k-create-page">
    <header class="k-create-header">
      <h2 class="k-create-title">{{ mode === 'create' ? 'New watch source' : `Edit ${name}` }}</h2>
      <p class="k-create-description">
        Monitor an RSS 2.0/Atom feed, track SHA-256 content changes on a webpage, or choose Mock for deterministic demo updates.
      </p>
    </header>
    <form class="k-create-surface" :aria-busy="submitting || loadingExisting" novalidate @submit.prevent="submit">
      <div class="k-create-body">
        <div class="k-create-fields">
          <label class="mr-field" for="mr-name">
            <span class="mr-field-label">Resource name</span>
            <input
              id="mr-name"
              v-model="sourceName"
              class="k-input"
              placeholder="acme-changelog"
              autocomplete="off"
              :disabled="mode === 'edit'"
              required
            />
            <span v-if="errors.name" class="mr-field-error" role="alert">{{ errors.name }}</span>
          </label>

          <label class="mr-field" for="mr-display-name">
            <span class="mr-field-label">Display name</span>
            <input id="mr-display-name" v-model="displayName" class="k-input" placeholder="Acme Changelog" required />
            <span v-if="errors.displayName" class="mr-field-error" role="alert">{{ errors.displayName }}</span>
          </label>

          <div class="mr-field">
            <label class="mr-field-label" for="mr-category">Category</label>
            <FormSelect
              id="mr-category"
              :model-value="category"
              :options="CATEGORY_OPTIONS"
              @update:model-value="(v) => (category = v as SourceCategory)"
            />
          </div>

          <div class="mr-field">
            <label class="mr-field-label" for="mr-source-type">Source type</label>
            <FormSelect
              id="mr-source-type"
              :model-value="sourceType"
              :options="SOURCE_TYPE_OPTIONS"
              @update:model-value="(v) => (sourceType = v as SourceType)"
            />
          </div>

          <label class="mr-field" for="mr-url">
            <span class="mr-field-label">Feed or page URL {{ requiresUrl ? '' : '(optional for mock)' }}</span>
            <input
              id="mr-url"
              v-model="url"
              class="k-input"
              type="url"
              :placeholder="sourceType === 'mock' ? 'Optional placeholder URL' : 'https://example.com/feed.xml'"
              :required="requiresUrl"
            />
            <span v-if="sourceType === 'mock'" class="mr-field-hint">
              Mock sources emit deterministic demo updates locally with zero external network requests.
            </span>
            <span v-if="errors.url" class="mr-field-error" role="alert">{{ errors.url }}</span>
          </label>

          <label class="mr-field" for="mr-interval">
            <span class="mr-field-label">Poll interval (minutes)</span>
            <input id="mr-interval" v-model.number="pollIntervalMinutes" class="k-input" type="number" min="15" max="10080" />
            <span v-if="errors.pollIntervalMinutes" class="mr-field-error" role="alert">{{ errors.pollIntervalMinutes }}</span>
          </label>

          <label class="mr-field" for="mr-tags">
            <span class="mr-field-label">Tags (comma or newline separated)</span>
            <textarea id="mr-tags" v-model="tagsText" class="k-input" rows="2" placeholder="pricing, rbac, changelog" />
          </label>

          <InlineNotification v-if="formError" tone="error" :message="formError" />
        </div>
      </div>
      <div class="k-create-actions">
        <a class="k-btn k-btn--ghost" :href="href(cancelPath)" @click="go(cancelPath, $event)">Cancel</a>
        <button class="k-btn k-btn--primary" type="submit" :disabled="submitting || loadingExisting">
          {{ submitting ? 'Saving…' : mode === 'create' ? 'Create watch source' : 'Save changes' }}
        </button>
      </div>
    </form>
  </section>
</template>
