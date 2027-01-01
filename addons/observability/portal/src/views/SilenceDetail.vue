<script setup lang="ts">
import ConditionsPanel from '@portal/portalkit/ConditionsPanel.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { isKubeNotFound } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { Check, Trash2, X } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { silencePhase, silenceTone, type SilenceRequest } from '../addon'
import { errorMessage, type ObservabilityAPI } from '../api'
import type { AssistantEvent, ObservabilityContext } from '../context'
import { askToDeleteSilence, removeSilence } from './remove'

const props = defineProps<{
  api: ObservabilityAPI
  ctx: ObservabilityContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const sr = ref<SilenceRequest | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const busy = ref(false)
const note = ref('')

async function load() {
  loading.value = true
  try {
    sr.value = await props.api.getSilence(props.name)
    error.value = null
  } catch (e) {
    error.value = isKubeNotFound(e) ? `SilenceRequest ${props.name} was not found.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.silencesWatchTarget(props.name)] }), load)

const phase = computed(() => (sr.value ? silencePhase(sr.value) : 'PendingApproval'))
const citedHere = computed(() => props.cited?.resource === 'silencerequests' && props.cited?.name === props.name)
watch(() => props.cited, event => {
  if (event?.resource === 'silencerequests' && event?.name === props.name) void load()
})

async function approve() {
  busy.value = true
  try {
    await props.api.approveSilence(props.name, note.value.trim())
    toast('ok', `Silence ${props.name} approved.`)
    note.value = ''
    await load()
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    busy.value = false
  }
}

async function reject() {
  if (!note.value.trim()) {
    error.value = 'Enter a decision note before rejecting.'
    return
  }
  busy.value = true
  try {
    await props.api.rejectSilence(props.name, note.value.trim())
    toast('info', `Silence ${props.name} rejected.`)
    note.value = ''
    await load()
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    busy.value = false
  }
}

async function revoke() {
  busy.value = true
  try {
    await props.api.revokeSilence(props.name, note.value.trim())
    toast('info', `Silence ${props.name} revoked.`)
    note.value = ''
    await load()
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    busy.value = false
  }
}

async function destroy() {
  if (!(await askToDeleteSilence(props.name))) return
  busy.value = true
  try {
    await removeSilence(props.api, props.name, sr.value?.metadata.uid)
    props.go('silences', undefined, { replace: true })
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <ResourceBackLink :href="href('silences') ?? ''" @back="go('silences', $event)">Silences &amp; Sources</ResourceBackLink>
  <ResourcePage
    :title="name"
    kind="SilenceRequest"
    :loaded="loaded && !!sr"
    :loading="loading"
    :error="error"
    :stale="!!sr && !!error"
    retryable
    @retry="load"
  >
    <template v-if="sr" #status>
      <StatusBadge :status="phase" :tone="silenceTone(phase)" />
    </template>
    <template #actions>
      <button v-if="sr && phase === 'PendingApproval'" class="k-btn k-btn--primary" type="button" :disabled="busy" @click="approve">
        <Check :size="14" aria-hidden="true" /> Approve
      </button>
      <button v-if="sr && phase === 'PendingApproval'" class="k-btn k-btn--danger" type="button" :disabled="busy" @click="reject">
        <X :size="14" aria-hidden="true" /> Reject
      </button>
      <button v-if="sr && phase === 'Active'" class="k-btn k-btn--danger" type="button" :disabled="busy" @click="revoke">
        Revoke
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="busy || !sr" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" /> Delete
      </button>
    </template>

    <div class="obs-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />
      <template v-if="sr">
        <ResourceSectionCard title="Request" description="Monitor silence parameters and requester.">
          <dl class="obs-facts">
            <dt>Source</dt><dd>{{ sr.spec?.sourceRef || '—' }}</dd>
            <dt>Monitor ID</dt><dd class="obs-mono">{{ sr.spec?.monitorID || '—' }}</dd>
            <dt>Monitor name</dt><dd>{{ sr.spec?.monitorName || '—' }}</dd>
            <dt>Duration</dt><dd>{{ sr.spec?.durationMinutes ?? 30 }} minutes</dd>
            <dt>Requester</dt><dd>{{ sr.spec?.requester || '—' }}</dd>
            <dt>Reason</dt><dd>{{ sr.spec?.reason || '—' }}</dd>
          </dl>
        </ResourceSectionCard>

        <ResourceSectionCard title="Decision &amp; Lifecycle" description="Approval metadata and TTL expiry.">
          <dl class="obs-facts">
            <dt>Phase</dt><dd><StatusBadge :status="phase" :tone="silenceTone(phase)" /></dd>
            <dt>External ID</dt><dd class="obs-mono">{{ sr.status?.externalSilenceID || '—' }}</dd>
            <dt>Approved by</dt><dd>{{ sr.status?.approvedBy || '—' }}</dd>
            <dt>Approved at</dt>
            <dd>
              <ResourceTimestamp v-if="sr.status?.approvedAt" :value="sr.status.approvedAt" label="Approved" />
              <span v-else>—</span>
            </dd>
            <dt>Expires at</dt>
            <dd>
              <ResourceTimestamp v-if="sr.status?.expiresAt" :value="sr.status.expiresAt" label="Expires" />
              <span v-else>—</span>
            </dd>
            <dt>Decision note</dt><dd>{{ sr.status?.decisionNote || '—' }}</dd>
          </dl>

          <div v-if="phase === 'PendingApproval' || phase === 'Active'" class="obs-note-box">
            <label class="obs-field-label" for="obs-decision-note">Operator note (required to reject)</label>
            <input id="obs-decision-note" v-model="note" class="k-input" placeholder="Add context for approval, rejection, or revocation" />
          </div>
        </ResourceSectionCard>

        <ConditionsPanel
          :conditions="sr.status?.conditions ?? []"
          :generation="sr.metadata.generation"
          :observed-generation="sr.status?.observedGeneration"
          empty-text="No conditions reported yet."
        />
      </template>
    </div>
  </ResourcePage>
</template>
