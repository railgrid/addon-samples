<script setup lang="ts">
import ConditionsPanel from '@portal/portalkit/ConditionsPanel.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { isKubeNotFound } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { Check, MessageSquare, ShieldBan, Trash2, X } from 'lucide-vue-next'
import { computed, onScopeDispose, ref, watch } from 'vue'
import {
  formatTimestamp,
  formatTTL,
  grantPhase,
  grantPhaseTone,
  type AccessGrant,
} from '../addon'
import { errorMessage, type K8sAccessAPI } from '../api'
import { canAskAssistant, type AssistantEvent, type K8sAccessContext } from '../context'
import { routePath } from '../routes'
import { askToDeleteGrant, removeGrant } from './remove'

const props = defineProps<{
  api: K8sAccessAPI
  ctx: K8sAccessContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const grant = ref<AccessGrant | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const actionError = ref('')
const deleting = ref(false)
const decision = ref<{ action: 'approve' | 'deny' | 'revoke'; note: string; busy: boolean } | null>(null)

const nowMs = ref(Date.now())
const ticker = window.setInterval(() => {
  nowMs.value = Date.now()
}, 1000)
onScopeDispose(() => window.clearInterval(ticker))

async function load() {
  loading.value = true
  try {
    grant.value = await props.api.getGrant(props.name)
    error.value = null
  } catch (e) {
    error.value = isKubeNotFound(e) ? `There is no AccessGrant ${props.name} in this workspace.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}
void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchGrants(props.name)] }), load)

const citedHere = computed(() => props.cited?.resource === 'accessgrants' && props.cited?.name === props.name)
watch(() => props.cited, event => {
  if (event?.resource === 'accessgrants' && event.name === props.name) void load()
})

const phase = computed(() => (grant.value ? grantPhase(grant.value) : ''))
const phaseTone = computed(() => grantPhaseTone(phase.value))
const showAsk = computed(() => canAskAssistant(props.ctx))
const ttlLabel = computed(() => formatTTL(grant.value?.status?.expiresAt, nowMs.value))

async function submitDecision() {
  if (!decision.value) return
  const current = decision.value
  if (current.action === 'deny' && !current.note.trim()) {
    actionError.value = 'A note is required when denying an access request.'
    return
  }
  decision.value = { ...current, busy: true }
  actionError.value = ''
  try {
    if (current.action === 'approve') {
      await props.api.approveGrant(props.name, current.note.trim() || undefined)
      toast('ok', `Access grant ${props.name} approved.`)
    } else if (current.action === 'deny') {
      await props.api.denyGrant(props.name, current.note.trim())
      toast('info', `Access grant ${props.name} denied.`)
    } else {
      await props.api.revokeGrant(props.name, current.note.trim() || undefined)
      toast('info', `Access grant ${props.name} revoked.`)
    }
    decision.value = null
    await load()
  } catch (e) {
    actionError.value = errorMessage(e)
    if (decision.value) decision.value = { ...decision.value, busy: false }
  }
}

function ask() {
  const g = grant.value
  const message = g
    ? `Summarize AccessGrant "${props.name}" in this workspace: policy "${g.spec?.policyRef ?? ''}", subject "${g.spec?.subject ?? ''}", phase "${phase.value}". Check its conditions and expiration.`
    : `Summarize AccessGrant "${props.name}" in this workspace.`
  props.ctx.askAssistant?.(message)
}

async function destroy() {
  if (!(await askToDeleteGrant(props.name))) return
  deleting.value = true
  try {
    await removeGrant(props.api, props.name, grant.value?.metadata.uid)
    props.go('accessgrants', undefined, { replace: true })
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <ResourceBackLink :href="href('accessgrants') ?? ''" @back="go('accessgrants', $event)">
    Access Grants
  </ResourceBackLink>
  <ResourcePage
    :title="name"
    kind="AccessGrant"
    :loaded="loaded && !!grant"
    :loading="loading"
    :error="error"
    :stale="!!grant && !!error"
    retryable
    @retry="load"
  >
    <template v-if="phase" #status>
      <StatusBadge :status="phase" :tone="phaseTone" />
    </template>
    <template #actions>
      <template v-if="phase === 'Pending'">
        <button class="k-btn k-btn--primary" type="button" @click="decision = { action: 'approve', note: '', busy: false }">
          <Check :size="14" aria-hidden="true" /> Approve
        </button>
        <button class="k-btn k-btn--danger" type="button" @click="decision = { action: 'deny', note: '', busy: false }">
          <X :size="14" aria-hidden="true" /> Deny
        </button>
      </template>
      <button
        v-if="phase === 'Active'"
        class="k-btn k-btn--danger"
        type="button"
        @click="decision = { action: 'revoke', note: '', busy: false }"
      >
        <ShieldBan :size="14" aria-hidden="true" /> Revoke
      </button>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" :disabled="!grant" @click="ask">
        <MessageSquare :size="14" aria-hidden="true" /> Ask the assistant
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="deleting || !grant" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" /> {{ deleting ? 'Deleting…' : 'Delete' }}
      </button>
    </template>

    <div class="ka-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />
      <InlineNotification v-if="actionError" tone="error" :message="actionError" dismissible @dismiss="actionError = ''" />
      <InlineNotification
        v-if="grant?.status?.lastError"
        tone="error"
        title="Last reconciliation error"
        :message="grant.status.lastError"
      />

      <form v-if="decision" class="ka-decision-card" @submit.prevent="submitDecision">
        <div class="ka-decision-header">
          <h3 class="ka-decision-title">
            {{ decision.action === 'approve' ? 'Approve' : decision.action === 'deny' ? 'Deny' : 'Revoke' }}
            access grant
          </h3>
          <button class="k-btn k-btn--text" type="button" @click="decision = null">Cancel</button>
        </div>
        <label class="ka-field" for="ka-detail-note">
          <span class="ka-field-label">
            {{ decision.action === 'deny' ? 'Denial reason (required)' : 'Note (optional)' }}
          </span>
          <input
            id="ka-detail-note"
            v-model="decision.note"
            class="k-input"
            :placeholder="decision.action === 'deny' ? 'Explain why this request is denied' : 'Optional audit note'"
            :required="decision.action === 'deny'"
          />
        </label>
        <div class="ka-decision-actions">
          <button class="k-btn k-btn--ghost" type="button" :disabled="decision.busy" @click="decision = null">
            Cancel
          </button>
          <button
            class="k-btn"
            :class="decision.action === 'approve' ? 'k-btn--primary' : 'k-btn--danger'"
            type="submit"
            :disabled="decision.busy"
          >
            {{
              decision.busy
                ? 'Submitting…'
                : decision.action === 'approve'
                  ? 'Confirm Approve'
                  : decision.action === 'deny'
                    ? 'Confirm Deny'
                    : 'Confirm Revoke'
            }}
          </button>
        </div>
      </form>

      <template v-if="grant">
        <ResourceSectionCard title="Request" description="Requested access parameters.">
          <dl class="ka-facts">
            <dt>Policy</dt>
            <dd>
              <a
                v-if="grant.spec?.policyRef"
                class="k-btn k-btn--text"
                :href="href(routePath({ page: 'policy-detail', name: grant.spec.policyRef }))"
                @click="go(routePath({ page: 'policy-detail', name: grant.spec.policyRef }), $event)"
              >
                {{ grant.spec.policyRef }}
              </a>
              <span v-else>—</span>
            </dd>
            <dt>Subject</dt><dd class="ka-mono">{{ grant.spec?.subject || '—' }}</dd>
            <dt>Duration</dt><dd>{{ grant.spec?.durationMinutes ?? 0 }} minutes</dd>
            <dt>Justification</dt><dd>{{ grant.spec?.justification || '—' }}</dd>
            <dt>Requested At</dt><dd>{{ formatTimestamp(grant.metadata.creationTimestamp) }}</dd>
          </dl>
        </ResourceSectionCard>

        <ResourceSectionCard title="Lifecycle & Audit" description="Approval decision, RBAC binding, and TTL.">
          <dl class="ka-facts">
            <dt>Phase</dt><dd><StatusBadge :status="phase" :tone="phaseTone" /></dd>
            <dt v-if="phase === 'Active'">Time Remaining</dt>
            <dd v-if="phase === 'Active'">
              <span class="ka-ttl" :class="ttlLabel === 'Expired' ? 'ka-ttl--expired' : 'ka-ttl--active'">
                {{ ttlLabel }}
              </span>
            </dd>
            <dt>Binding Name</dt><dd class="ka-mono">{{ grant.status?.bindingName || '—' }}</dd>
            <dt>Approved By</dt><dd>{{ grant.status?.approvedBy || '—' }}</dd>
            <dt>Approved At</dt><dd>{{ formatTimestamp(grant.status?.approvedAt) }}</dd>
            <dt>Expires At</dt><dd>{{ formatTimestamp(grant.status?.expiresAt) }}</dd>
            <dt>Revoked / Denied By</dt><dd>{{ grant.status?.revokedBy || '—' }}</dd>
            <dt>Revoked / Denied At</dt><dd>{{ formatTimestamp(grant.status?.revokedAt) }}</dd>
            <dt>Decision Note</dt><dd>{{ grant.status?.decisionNote || '—' }}</dd>
          </dl>
        </ResourceSectionCard>

        <ConditionsPanel
          :conditions="grant.status?.conditions ?? []"
          :generation="grant.metadata.generation"
          :observed-generation="grant.status?.observedGeneration"
          empty-text="No reconciliation conditions reported yet."
        />
      </template>
    </div>
  </ResourcePage>
</template>
