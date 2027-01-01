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
import { Check, MessageSquare, ShieldOff, Trash2 } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import {
  DEFAULT_OVERRIDE_DURATION_MINUTES,
  formatTimestamp,
  overridePhase,
  phaseTone,
  type DeployOverride,
} from '../addon'
import { errorMessage, type ReleaseGatesAPI } from '../api'
import { canAskAssistant, type AssistantEvent, type ReleaseGatesContext } from '../context'
import { routePath } from '../routes'
import { askDeleteOverride, deleteOverride } from './confirm'

const props = defineProps<{
  api: ReleaseGatesAPI
  ctx: ReleaseGatesContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const ovr = ref<DeployOverride | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const deleting = ref(false)
const decision = ref<{ action: 'approve' | 'deny' | 'revoke'; note: string } | null>(null)
const decisionBusy = ref(false)
const decisionError = ref('')

async function load() {
  loading.value = true
  try {
    ovr.value = await props.api.getOverride(props.name)
    error.value = null
  } catch (e) {
    error.value = isKubeNotFound(e) ? `DeployOverride "${props.name}" was not found.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.overridesWatchTarget(props.name)] }), load)

const citedHere = computed(() => props.cited?.resource === 'deployoverrides' && props.cited?.name === props.name)
watch(() => props.cited, event => {
  if (event?.resource === 'deployoverrides' && event?.name === props.name) void load()
})

const phase = computed(() => (ovr.value ? overridePhase(ovr.value) : ''))
const showAsk = computed(() => canAskAssistant(props.ctx))

function openDecision(action: 'approve' | 'deny' | 'revoke') {
  decisionError.value = ''
  decision.value = { action, note: '' }
}

async function submitDecision() {
  if (!decision.value) return
  const { action, note } = decision.value
  if (action === 'deny' && !note.trim()) {
    decisionError.value = 'A note is required when denying an override.'
    return
  }
  decisionBusy.value = true
  decisionError.value = ''
  try {
    if (action === 'approve') {
      await props.api.approveOverride(props.name, note)
      toast('ok', `Override ${props.name} approved.`)
    } else if (action === 'deny') {
      await props.api.denyOverride(props.name, note)
      toast('info', `Override ${props.name} denied.`)
    } else {
      await props.api.revokeOverride(props.name, note)
      toast('info', `Override ${props.name} revoked.`)
    }
    decision.value = null
    await load()
  } catch (e) {
    decisionError.value = errorMessage(e)
  } finally {
    decisionBusy.value = false
  }
}

function ask() {
  const item = ovr.value
  const message = item
    ? `Review DeployOverride "${props.name}" (phase: ${phase.value}, freeze: ${item.spec?.freezeRef ?? ''}, target: ${item.spec?.environment ?? ''}${item.spec?.service ? '/' + item.spec.service : ''}, duration: ${item.spec?.durationMinutes ?? DEFAULT_OVERRIDE_DURATION_MINUTES}m). Justification: "${item.spec?.justification ?? ''}".`
    : `Explain DeployOverride "${props.name}" in this workspace.`
  props.ctx.askAssistant?.(message)
}

async function destroy() {
  if (!(await askDeleteOverride(props.name))) return
  deleting.value = true
  try {
    await deleteOverride(props.api, props.name, ovr.value?.metadata.uid)
    props.go('overrides', undefined, { replace: true })
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <ResourceBackLink :href="href('overrides') ?? ''" @back="go('overrides', $event)">Overrides</ResourceBackLink>
  <ResourcePage
    :title="name"
    kind="DeployOverride"
    :loaded="loaded && !!ovr"
    :loading="loading"
    :error="error"
    :stale="!!ovr && !!error"
    retryable
    @retry="load"
  >
    <template v-if="phase" #status>
      <StatusBadge :status="phase" :tone="phaseTone(phase)" />
    </template>
    <template #actions>
      <template v-if="phase === 'Pending'">
        <button class="k-btn k-btn--primary" type="button" @click="openDecision('approve')">
          <Check :size="14" aria-hidden="true" /> Approve
        </button>
        <button class="k-btn k-btn--danger" type="button" @click="openDecision('deny')">Deny</button>
      </template>
      <button v-else-if="phase === 'Approved'" class="k-btn k-btn--danger" type="button" @click="openDecision('revoke')">
        <ShieldOff :size="14" aria-hidden="true" /> Revoke
      </button>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" :disabled="!ovr" @click="ask">
        <MessageSquare :size="14" aria-hidden="true" /> Ask the assistant
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="deleting || !ovr" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" /> {{ deleting ? 'Deleting…' : 'Delete' }}
      </button>
    </template>

    <div class="rg-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply. Showing current live state."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />

      <section v-if="decision" class="rg-decision-drawer" aria-label="Override decision">
        <h3 class="rg-panel__title">
          {{ decision.action === 'approve' ? 'Approve' : decision.action === 'deny' ? 'Deny' : 'Revoke' }} override
        </h3>
        <form class="rg-sections" @submit.prevent="submitDecision">
          <label class="rg-field" for="rg-detail-decision-note">
            <span class="rg-field-label">{{ decision.action === 'deny' ? 'Note (required)' : 'Note (optional)' }}</span>
            <input id="rg-detail-decision-note" v-model="decision.note" class="k-input" />
          </label>
          <InlineNotification v-if="decisionError" tone="error" :message="decisionError" dismissible @dismiss="decisionError = ''" />
          <div class="rg-form-actions">
            <button class="k-btn k-btn--ghost" type="button" @click="decision = null">Cancel</button>
            <button
              class="k-btn"
              :class="decision.action === 'approve' ? 'k-btn--primary' : 'k-btn--danger'"
              type="submit"
              :disabled="decisionBusy"
            >
              {{ decisionBusy ? 'Saving…' : 'Confirm' }}
            </button>
          </div>
        </form>
      </section>

      <template v-if="ovr">
        <ResourceSectionCard title="Request" description="Requested exception scope and justification.">
          <dl class="rg-facts">
            <dt>Freeze window</dt>
            <dd>
              <a
                v-if="ovr.spec?.freezeRef"
                class="k-btn k-btn--text k-table-resource-link"
                :href="href(routePath({ page: 'freeze-detail', name: ovr.spec.freezeRef }))"
                @click="go(routePath({ page: 'freeze-detail', name: ovr.spec.freezeRef }), $event)"
              >
                {{ ovr.spec.freezeRef }}
              </a>
              <span v-else>—</span>
            </dd>
            <dt>Environment</dt><dd>{{ ovr.spec?.environment || '—' }}</dd>
            <dt>Service</dt><dd>{{ ovr.spec?.service || 'All services' }}</dd>
            <dt>Requester</dt><dd>{{ ovr.spec?.requester || '—' }}</dd>
            <dt>Duration</dt><dd>{{ ovr.spec?.durationMinutes ?? DEFAULT_OVERRIDE_DURATION_MINUTES }} minutes</dd>
            <dt>Justification</dt><dd>{{ ovr.spec?.justification || '—' }}</dd>
          </dl>
        </ResourceSectionCard>

        <ResourceSectionCard title="Decision & TTL" description="Audit record for this override.">
          <dl class="rg-facts">
            <dt>Phase</dt><dd><StatusBadge :status="phase" :tone="phaseTone(phase)" /></dd>
            <dt>Reviewed by</dt><dd>{{ ovr.status?.approvedBy || '—' }}</dd>
            <dt>Approved at</dt><dd>{{ formatTimestamp(ovr.status?.approvedAt) }}</dd>
            <dt>Expires at</dt><dd>{{ formatTimestamp(ovr.status?.expiresAt) }}</dd>
            <dt>Decision note</dt><dd>{{ ovr.status?.decisionNote || '—' }}</dd>
          </dl>
        </ResourceSectionCard>

        <ConditionsPanel
          :conditions="ovr.status?.conditions ?? []"
          :generation="ovr.metadata.generation"
          :observed-generation="ovr.status?.observedGeneration"
          empty-text="No reconciliation conditions reported yet."
        />
      </template>
    </div>
  </ResourcePage>
</template>
