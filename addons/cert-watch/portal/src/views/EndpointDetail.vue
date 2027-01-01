<script setup lang="ts">
// Endpoint detail: SANs, issuer, validity dates, resolved IPs, HTTP status,
// read-only certificate chain inspection disclosure, Check now, and Ask the assistant.
import ConditionsPanel from '@portal/portalkit/ConditionsPanel.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceStatCards, { type ResourceStatCard } from '@portal/portalkit/ResourceStatCards.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { isKubeNotFound } from '@portal/portalkit/kube'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  ChevronDown,
  ChevronUp,
  Clock,
  Globe,
  MessageSquare,
  RefreshCw,
  ShieldCheck,
  Trash2,
} from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { errorMessage, type CertWatchAPI } from '../api'
import {
  daysBadgeClass,
  daysRemainingLabel,
  effectivePort,
  effectiveProbeMode,
  endpointHealth,
  formatShortDate,
  healthTone,
  type ProbeResult,
  type WatchedEndpoint,
} from '../addon'
import { canAskAssistant, type AssistantEvent, type CertWatchContext } from '../context'
import { askToDelete, remove } from './remove'

const props = defineProps<{
  api: CertWatchAPI
  ctx: CertWatchContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const endpoint = ref<WatchedEndpoint | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const checkBusy = ref(false)
const checkError = ref('')
const checkNotice = ref('')
const chainOpen = ref(false)
const chainLoading = ref(false)
const chainError = ref('')
const chainData = ref<ProbeResult | null>(null)
const deleting = ref(false)

async function load() {
  loading.value = true
  try {
    endpoint.value = await props.api.get(props.name)
    error.value = null
  } catch (e) {
    error.value = isKubeNotFound(e) ? `There is no WatchedEndpoint ${props.name} in this workspace.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}
void load()

useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchTarget(props.name)] }), load)

const citedHere = computed(() => props.cited?.name === props.name)
watch(() => props.cited, event => {
  if (event?.name === props.name) void load()
})

const health = computed(() => (endpoint.value ? endpointHealth(endpoint.value) : null))
const tone = computed(() => (health.value ? healthTone(health.value) : 'muted'))
const showAsk = computed(() => canAskAssistant(props.ctx))

const summaryCards = computed<ResourceStatCard[]>(() => {
  if (!endpoint.value) return []
  const ep = endpoint.value
  return [
    {
      id: 'health',
      label: 'Health',
      value: endpointHealth(ep),
      icon: ShieldCheck,
      tone: healthTone(endpointHealth(ep)) === 'muted' ? 'default' : healthTone(endpointHealth(ep)) as 'success' | 'warning' | 'danger',
    },
    {
      id: 'days',
      label: 'Days Remaining',
      value: daysRemainingLabel(ep),
      detail: ep.status?.notAfter ? `Expires ${formatShortDate(ep.status.notAfter)}` : 'Not checked yet',
      icon: Clock,
      tone: healthTone(endpointHealth(ep)) === 'muted' ? 'default' : healthTone(endpointHealth(ep)) as 'success' | 'warning' | 'danger',
    },
    {
      id: 'http',
      label: 'HTTP Status',
      value: ep.status?.httpStatus ? String(ep.status.httpStatus) : '—',
      detail: ep.spec?.path ? ep.spec.path : 'No HTTP check path',
      icon: Globe,
      tone: ep.status?.httpStatus && ep.status.httpStatus >= 400 ? 'warning' : 'default',
    },
    {
      id: 'mode',
      label: 'Probe Mode',
      value: effectiveProbeMode(ep),
      detail: `Every ${ep.spec?.checkIntervalMinutes ?? 60}m`,
      icon: RefreshCw,
      tone: 'default',
    },
  ]
})

async function runCheckNow() {
  checkBusy.value = true
  checkError.value = ''
  checkNotice.value = ''
  try {
    const res = await props.api.checkNow(props.name)
    checkNotice.value = `Probe completed: ${res.result.health} (${res.result.daysRemaining} days remaining).`
    if (chainOpen.value) {
      chainData.value = res.result
    }
    await load()
  } catch (e) {
    checkError.value = errorMessage(e)
  } finally {
    checkBusy.value = false
  }
}

async function toggleChain() {
  chainOpen.value = !chainOpen.value
  if (chainOpen.value && !chainData.value && !chainLoading.value) {
    await fetchChain()
  }
}

async function fetchChain() {
  chainLoading.value = true
  chainError.value = ''
  try {
    chainData.value = await props.api.inspectChain(props.name)
  } catch (e) {
    chainError.value = errorMessage(e)
  } finally {
    chainLoading.value = false
  }
}

function ask() {
  const ep = endpoint.value
  const message = ep
    ? `Analyze the TLS certificate status for WatchedEndpoint "${props.name}" (${ep.spec?.host ?? ''}:${effectivePort(ep)}). ` +
      `Health is ${endpointHealth(ep)}, days remaining: ${daysRemainingLabel(ep)}, issuer: "${ep.status?.issuer ?? 'unknown'}". ` +
      `What should we inspect or do next?`
    : `Analyze the TLS certificate status for WatchedEndpoint "${props.name}".`
  props.ctx.askAssistant?.(message)
}

async function destroy() {
  if (!(await askToDelete(props.name))) return
  deleting.value = true
  try {
    await remove(props.api, props.name, endpoint.value?.metadata.uid)
    props.go('watchedendpoints', undefined, { replace: true })
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <ResourceBackLink :href="href('watchedendpoints') ?? ''" @back="go('watchedendpoints', $event)">
    Cert Watch
  </ResourceBackLink>

  <ResourcePage
    :title="endpoint?.spec?.displayName || name"
    kind="WatchedEndpoint"
    :loaded="loaded && !!endpoint"
    :loading="loading"
    :error="error"
    :stale="!!endpoint && !!error"
    retryable
    @retry="load"
  >
    <template v-if="health" #status>
      <StatusBadge :status="health" :tone="tone" />
    </template>
    <template #actions>
      <button class="k-btn k-btn--primary" type="button" :disabled="checkBusy || !endpoint" @click="runCheckNow">
        <RefreshCw :size="14" aria-hidden="true" /> {{ checkBusy ? 'Checking…' : 'Check now' }}
      </button>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" :disabled="!endpoint" @click="ask">
        <MessageSquare :size="14" aria-hidden="true" /> Ask the assistant
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="deleting || !endpoint" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" /> {{ deleting ? 'Deleting…' : 'Delete' }}
      </button>
    </template>

    <div class="cw-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply. Showing current certificate state."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />
      <InlineNotification
        v-if="checkNotice"
        tone="success"
        :message="checkNotice"
        dismissible
        @dismiss="checkNotice = ''"
      />
      <InlineNotification
        v-if="checkError"
        tone="error"
        :message="`Check failed: ${checkError}`"
        dismissible
        @dismiss="checkError = ''"
      />
      <InlineNotification
        v-if="endpoint?.status?.lastError"
        tone="error"
        title="Last probe error"
        :message="endpoint.status.lastError"
      />

      <template v-if="endpoint">
        <ResourceStatCards :cards="summaryCards" aria-label="Endpoint certificate metrics" />

        <ResourceSectionCard title="Certificate Details" description="Latest leaf certificate metadata and network resolution.">
          <dl class="cw-facts">
            <dt>Days Remaining</dt>
            <dd><span :class="daysBadgeClass(endpoint)">{{ daysRemainingLabel(endpoint) }}</span></dd>
            <dt>Subject</dt>
            <dd class="cw-mono">{{ endpoint.status?.subject || '—' }}</dd>
            <dt>Issuer</dt>
            <dd>{{ endpoint.status?.issuer || '—' }}</dd>
            <dt>Valid From</dt>
            <dd>{{ formatShortDate(endpoint.status?.notBefore) }}</dd>
            <dt>Valid Until</dt>
            <dd>{{ formatShortDate(endpoint.status?.notAfter) }}</dd>
            <dt>SANs</dt>
            <dd>
              <div v-if="endpoint.status?.sans?.length" class="cw-chips">
                <span v-for="san in endpoint.status.sans" :key="san" class="k-badge k-badge--muted cw-mono">{{ san }}</span>
              </div>
              <span v-else>—</span>
            </dd>
            <dt>Resolved IPs</dt>
            <dd>
              <div v-if="endpoint.status?.resolvedIPs?.length" class="cw-chips">
                <span v-for="ip in endpoint.status.resolvedIPs" :key="ip" class="k-badge k-badge--muted cw-mono">{{ ip }}</span>
              </div>
              <span v-else>—</span>
            </dd>
            <dt>HTTP Status</dt>
            <dd>{{ endpoint.status?.httpStatus ? endpoint.status.httpStatus : '—' }}</dd>
            <dt>Last Checked</dt>
            <dd>{{ formatShortDate(endpoint.status?.lastCheckedAt) }}</dd>
          </dl>
        </ResourceSectionCard>

        <ResourceSectionCard title="Endpoint Configuration" description="Target host, probe mode, and alert thresholds.">
          <dl class="cw-facts">
            <dt>Object Name</dt>
            <dd class="cw-mono">{{ endpoint.metadata.name }}</dd>
            <dt>Host &amp; Port</dt>
            <dd class="cw-mono">{{ endpoint.spec?.host }}:{{ effectivePort(endpoint) }}</dd>
            <dt>HTTP Check Path</dt>
            <dd class="cw-mono">{{ endpoint.spec?.path || '—' }}</dd>
            <dt>Probe Mode</dt>
            <dd><span class="k-badge k-badge--muted">{{ effectiveProbeMode(endpoint) }}</span></dd>
            <dt>Thresholds</dt>
            <dd>
              Warn ≤ {{ endpoint.spec?.warnDaysBeforeExpiry ?? 30 }}d · Critical ≤ {{ endpoint.spec?.criticalDaysBeforeExpiry ?? 7 }}d
            </dd>
            <dt>Check Interval</dt>
            <dd>Every {{ endpoint.spec?.checkIntervalMinutes ?? 60 }} minutes</dd>
            <dt>Tags</dt>
            <dd>
              <div v-if="endpoint.spec?.tags?.length" class="cw-chips">
                <span v-for="tag in endpoint.spec.tags" :key="tag" class="k-badge k-badge--muted">{{ tag }}</span>
              </div>
              <span v-else>—</span>
            </dd>
          </dl>
        </ResourceSectionCard>

        <ResourceSectionCard title="Certificate Chain Inspection" description="Live read-only inspection via the inspect-chain verb.">
          <div class="cw-chain-summary">
            <button class="k-btn k-btn--ghost" type="button" @click="toggleChain">
              <ChevronUp v-if="chainOpen" :size="14" aria-hidden="true" />
              <ChevronDown v-else :size="14" aria-hidden="true" />
              {{ chainOpen ? 'Hide certificate chain' : 'Inspect certificate chain' }}
            </button>
            <button
              v-if="chainOpen"
              class="k-btn k-btn--text"
              type="button"
              :disabled="chainLoading"
              @click="fetchChain"
            >
              <RefreshCw :size="13" aria-hidden="true" /> {{ chainLoading ? 'Refreshing…' : 'Refresh chain' }}
            </button>
          </div>

          <div v-if="chainOpen">
            <InlineNotification v-if="chainError" tone="error" :message="`Chain inspection failed: ${chainError}`" />
            <p v-else-if="chainLoading && !chainData" class="cw-muted">Inspecting certificate chain…</p>
            <template v-else-if="chainData">
              <dl class="cw-facts" style="margin-bottom: 12px;">
                <dt>TLS Version</dt>
                <dd>{{ chainData.tlsVersion || '—' }}</dd>
                <dt>Cipher Suite</dt>
                <dd class="cw-mono">{{ chainData.cipherSuite || '—' }}</dd>
                <dt>Verified</dt>
                <dd>
                  <StatusBadge :status="chainData.verified ? 'Verified' : 'Unverified'" :tone="chainData.verified ? 'success' : 'warning'" />
                </dd>
              </dl>

              <ul v-if="chainData.chain?.length" class="cw-chain-list">
                <li v-for="(cert, idx) in chainData.chain" :key="`${cert.serialNumber}-${idx}`" class="cw-chain-item">
                  <div class="cw-chain-item__header">
                    <h4 class="cw-chain-item__title">
                      {{ idx === 0 ? 'Leaf' : cert.isCA ? 'CA' : 'Intermediate' }}: {{ cert.subject }}
                    </h4>
                    <span class="k-badge k-badge--muted">{{ cert.isCA ? 'CA' : 'End-Entity' }}</span>
                  </div>
                  <dl class="cw-facts">
                    <dt>Issuer</dt>
                    <dd>{{ cert.issuer }}</dd>
                    <dt>Serial</dt>
                    <dd class="cw-mono">{{ cert.serialNumber }}</dd>
                    <dt>Validity</dt>
                    <dd>{{ formatShortDate(cert.notBefore) }} → {{ formatShortDate(cert.notAfter) }}</dd>
                    <dt>Algorithms</dt>
                    <dd>{{ cert.publicKeyAlgorithm || '—' }} · {{ cert.signatureAlgorithm || '—' }}</dd>
                    <dt v-if="cert.dnsNames?.length">DNS SANs</dt>
                    <dd v-if="cert.dnsNames?.length" class="cw-chips">
                      <span v-for="dns in cert.dnsNames" :key="dns" class="k-badge k-badge--muted cw-mono">{{ dns }}</span>
                    </dd>
                    <dt v-if="cert.ipAddresses?.length">IP SANs</dt>
                    <dd v-if="cert.ipAddresses?.length" class="cw-chips">
                      <span v-for="ip in cert.ipAddresses" :key="ip" class="k-badge k-badge--muted cw-mono">{{ ip }}</span>
                    </dd>
                  </dl>
                </li>
              </ul>
              <p v-else class="cw-muted">No certificates were returned by the endpoint.</p>
            </template>
          </div>
        </ResourceSectionCard>

        <ConditionsPanel
          :conditions="endpoint.status?.conditions ?? []"
          :generation="endpoint.metadata.generation"
          :observed-generation="endpoint.status?.observedGeneration"
          empty-text="The add-on has not reported conditions for this endpoint yet."
        />
      </template>
    </div>
  </ResourcePage>
</template>
