<script setup lang="ts">
// Create a new WatchedEndpoint with FormSelect for probe mode and inline validation.
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { ref } from 'vue'
import { errorMessage, type CertWatchAPI } from '../api'
import { NAME_PATTERN, newWatchedEndpoint, type ProbeMode } from '../addon'
import { routePath } from '../routes'

const props = defineProps<{
  api: CertWatchAPI
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const modeOptions: FormSelectOption[] = [
  { value: 'live', label: 'Live (real TCP/TLS probe)' },
  { value: 'mock', label: 'Mock (deterministic demo cert)' },
]

const name = ref('')
const displayName = ref('')
const host = ref('')
const port = ref('443')
const path = ref('')
const probeMode = ref<ProbeMode>('live')
const warnDays = ref('30')
const criticalDays = ref('7')
const intervalMinutes = ref('60')
const tagsText = ref('')

const errors = ref<Record<string, string>>({})
const formError = ref('')
const submitting = ref(false)

function validate(): boolean {
  const next: Record<string, string> = {}
  if (!NAME_PATTERN.test(name.value) || name.value.length > 63) {
    next.name = 'Lowercase letters, digits, and dashes (max 63 chars).'
  }
  if (!host.value.trim() || host.value.trim().length > 253) {
    next.host = 'Enter a valid hostname or IP address.'
  }
  const parsedPort = Number(port.value)
  if (!Number.isInteger(parsedPort) || parsedPort < 1 || parsedPort > 65535) {
    next.port = 'Port must be an integer between 1 and 65535.'
  }
  const parsedWarn = Number(warnDays.value)
  const parsedCrit = Number(criticalDays.value)
  if (!Number.isInteger(parsedWarn) || parsedWarn < 1 || parsedWarn > 365) {
    next.warnDays = 'Warn threshold must be between 1 and 365 days.'
  }
  if (!Number.isInteger(parsedCrit) || parsedCrit < 1 || parsedCrit > 365) {
    next.criticalDays = 'Critical threshold must be between 1 and 365 days.'
  } else if (Number.isInteger(parsedWarn) && parsedCrit >= parsedWarn) {
    next.criticalDays = 'Critical threshold should be less than warning threshold.'
  }
  const parsedInterval = Number(intervalMinutes.value)
  if (!Number.isInteger(parsedInterval) || parsedInterval < 5 || parsedInterval > 10080) {
    next.intervalMinutes = 'Interval must be between 5 and 10080 minutes.'
  }
  errors.value = next
  return Object.keys(next).length === 0
}

async function submit() {
  formError.value = ''
  if (!validate()) return
  submitting.value = true
  try {
    const tags = tagsText.value
      .split(',')
      .map(t => t.trim())
      .filter(Boolean)
    await props.api.create(newWatchedEndpoint(name.value, {
      displayName: displayName.value.trim() || undefined,
      host: host.value.trim(),
      port: Number(port.value),
      path: path.value.trim() || undefined,
      probeMode: probeMode.value,
      warnDaysBeforeExpiry: Number(warnDays.value),
      criticalDaysBeforeExpiry: Number(criticalDays.value),
      checkIntervalMinutes: Number(intervalMinutes.value),
      tags,
    }))
    props.go(routePath({ page: 'detail', name: name.value }), undefined, { replace: true })
  } catch (e) {
    formError.value = isKubeAlreadyExists(e)
      ? `A WatchedEndpoint named ${name.value} already exists.`
      : errorMessage(e)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <section class="k-create-page">
    <header class="k-create-header">
      <h2 class="k-create-title">New watched endpoint</h2>
      <p class="k-create-description">
        Monitor a TLS endpoint's certificate expiry, SANs, chain, DNS resolution, and optional HTTP health check.
      </p>
    </header>
    <form class="k-create-surface" :aria-busy="submitting" novalidate @submit.prevent="submit">
      <div class="k-create-body">
        <div class="k-create-fields">
          <div class="cw-form-grid">
            <label class="cw-field" for="cw-name">
              <span class="cw-field-label">Object Name</span>
              <input
                id="cw-name"
                v-model="name"
                class="k-input"
                placeholder="prod-api"
                autocomplete="off"
                required
                :aria-invalid="errors.name ? 'true' : undefined"
              />
              <span v-if="errors.name" class="cw-field-error" role="alert">{{ errors.name }}</span>
            </label>

            <label class="cw-field" for="cw-display-name">
              <span class="cw-field-label">Display Name (optional)</span>
              <input
                id="cw-display-name"
                v-model="displayName"
                class="k-input"
                placeholder="Production API"
                autocomplete="off"
              />
            </label>
          </div>

          <div class="cw-form-grid">
            <label class="cw-field" for="cw-host">
              <span class="cw-field-label">Host</span>
              <input
                id="cw-host"
                v-model="host"
                class="k-input"
                placeholder="api.example.com"
                autocomplete="off"
                required
                :aria-invalid="errors.host ? 'true' : undefined"
              />
              <span v-if="errors.host" class="cw-field-error" role="alert">{{ errors.host }}</span>
            </label>

            <label class="cw-field" for="cw-port">
              <span class="cw-field-label">Port</span>
              <input
                id="cw-port"
                v-model="port"
                class="k-input"
                type="number"
                min="1"
                max="65535"
                required
                :aria-invalid="errors.port ? 'true' : undefined"
              />
              <span v-if="errors.port" class="cw-field-error" role="alert">{{ errors.port }}</span>
            </label>
          </div>

          <div class="cw-form-grid">
            <label class="cw-field" for="cw-path">
              <span class="cw-field-label">HTTP Check Path (optional)</span>
              <input
                id="cw-path"
                v-model="path"
                class="k-input"
                placeholder="/healthz"
                autocomplete="off"
              />
            </label>

            <div class="cw-field">
              <label class="cw-field-label" for="cw-probe-mode">Probe Mode</label>
              <FormSelect
                id="cw-probe-mode"
                v-model="probeMode"
                :options="modeOptions"
                aria-label="Probe mode"
              />
              <span class="cw-field-hint">Use mock mode for deterministic offline demos (api / staging / legacy hosts).</span>
            </div>
          </div>

          <div class="cw-form-grid">
            <label class="cw-field" for="cw-warn-days">
              <span class="cw-field-label">Warn Days Before Expiry</span>
              <input
                id="cw-warn-days"
                v-model="warnDays"
                class="k-input"
                type="number"
                min="1"
                max="365"
                :aria-invalid="errors.warnDays ? 'true' : undefined"
              />
              <span v-if="errors.warnDays" class="cw-field-error" role="alert">{{ errors.warnDays }}</span>
            </label>

            <label class="cw-field" for="cw-crit-days">
              <span class="cw-field-label">Critical Days Before Expiry</span>
              <input
                id="cw-crit-days"
                v-model="criticalDays"
                class="k-input"
                type="number"
                min="1"
                max="365"
                :aria-invalid="errors.criticalDays ? 'true' : undefined"
              />
              <span v-if="errors.criticalDays" class="cw-field-error" role="alert">{{ errors.criticalDays }}</span>
            </label>

            <label class="cw-field" for="cw-interval">
              <span class="cw-field-label">Check Interval (minutes)</span>
              <input
                id="cw-interval"
                v-model="intervalMinutes"
                class="k-input"
                type="number"
                min="5"
                max="10080"
                :aria-invalid="errors.intervalMinutes ? 'true' : undefined"
              />
              <span v-if="errors.intervalMinutes" class="cw-field-error" role="alert">{{ errors.intervalMinutes }}</span>
            </label>
          </div>

          <label class="cw-field" for="cw-tags">
            <span class="cw-field-label">Tags (comma-separated, optional)</span>
            <input
              id="cw-tags"
              v-model="tagsText"
              class="k-input"
              placeholder="prod, ingress, payments"
              autocomplete="off"
            />
          </label>

          <InlineNotification v-if="formError" tone="error" :message="formError" />
        </div>
      </div>
      <div class="k-create-actions">
        <a class="k-btn k-btn--ghost" :href="href('watchedendpoints')" @click="go('watchedendpoints', $event)">Cancel</a>
        <button class="k-btn k-btn--primary" type="submit" :disabled="submitting">
          {{ submitting ? 'Creating…' : 'Create endpoint' }}
        </button>
      </div>
    </form>
  </section>
</template>
