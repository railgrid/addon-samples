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
import { MessageSquare, Trash2 } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { errorMessage, type OnCallAPI } from '../api'
import { incidentPhase, phaseTone, severityTone, type Incident, type TimelineEvent } from '../addon'
import { canAskAssistant, type AssistantEvent, type OnCallContext } from '../context'
import { askToDeleteIncident, removeIncident } from './remove'

const props = defineProps<{
  api: OnCallAPI
  ctx: OnCallContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const incident = ref<Incident | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const deleting = ref(false)

const events = ref<TimelineEvent[]>([])
const timelineLoaded = ref(false)
const timelineError = ref<string | null>(null)

const noteText = ref('')
const noteSaving = ref(false)
const actionError = ref('')
const actionMode = ref<'ack' | 'escalate' | 'resolve' | null>(null)
const escalateTarget = ref('')
const actionNote = ref('')
const postmortemInput = ref('')
const actionSaving = ref(false)

async function load() {
  loading.value = true
  try {
    incident.value = await props.api.getIncident(props.name)
    error.value = null
    if (incident.value.metadata.uid) {
      await loadTimeline(incident.value.metadata.uid)
    }
  } catch (e) {
    error.value = isKubeNotFound(e) ? `Incident ${props.name} was not found.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

async function loadTimeline(uid: string) {
  try {
    const res = await props.api.timeline(uid, 50)
    events.value = res.events ?? []
    timelineError.value = null
  } catch (e) {
    timelineError.value = errorMessage(e)
  } finally {
    timelineLoaded.value = true
  }
}

void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchIncidents(props.name)] }), load)

const citedHere = computed(() => props.cited?.resource === 'incidents' && props.cited?.name === props.name)
watch(() => props.cited, ev => {
  if (ev?.resource === 'incidents' && ev.name === props.name) void load()
})

const phase = computed(() => (incident.value ? incidentPhase(incident.value) : ''))
const severity = computed(() => incident.value?.spec?.severity ?? '')

async function submitNote() {
  if (!noteText.value.trim()) return
  actionError.value = ''
  noteSaving.value = true
  try {
    await props.api.addNote(props.name, noteText.value)
    noteText.value = ''
    toast('info', 'Timeline note added.')
    if (incident.value?.metadata.uid) await loadTimeline(incident.value.metadata.uid)
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    noteSaving.value = false
  }
}

function openAction(mode: 'ack' | 'escalate' | 'resolve') {
  actionError.value = ''
  actionNote.value = ''
  escalateTarget.value = ''
  postmortemInput.value = incident.value?.status?.postmortemDraft ?? ''
  actionMode.value = mode
}

async function submitAction() {
  if (!actionMode.value) return
  actionError.value = ''
  if (actionMode.value === 'escalate' && !escalateTarget.value.trim()) {
    actionError.value = 'Escalation target is required.'
    return
  }
  if (actionMode.value === 'resolve' && !actionNote.value.trim()) {
    actionError.value = 'Resolution note is required.'
    return
  }
  actionSaving.value = true
  try {
    if (actionMode.value === 'ack') {
      await props.api.ackIncident(props.name, actionNote.value)
      toast('info', `Incident ${props.name} acknowledged.`)
    } else if (actionMode.value === 'escalate') {
      await props.api.escalateIncident(props.name, escalateTarget.value, actionNote.value)
      toast('info', `Escalated to ${escalateTarget.value.trim()}.`)
    } else {
      await props.api.resolveIncident(props.name, actionNote.value, postmortemInput.value)
      toast('info', `Incident ${props.name} resolved.`)
    }
    actionMode.value = null
    await load()
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    actionSaving.value = false
  }
}

const showAsk = computed(() => canAskAssistant(props.ctx))
function ask() {
  const title = incident.value?.spec?.title ?? props.name
  props.ctx.askAssistant?.(`Inspect incident "${props.name}" (${title}) and its timeline, summarize what happened, and draft a thorough postmortem.`)
}

async function destroy() {
  if (!(await askToDeleteIncident(props.name))) return
  deleting.value = true
  try {
    await removeIncident(props.api, props.name, incident.value?.metadata.uid)
    props.go('incidents', undefined, { replace: true })
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <ResourceBackLink :href="href('incidents') ?? ''" @back="go('incidents', $event)">Incidents</ResourceBackLink>
  <ResourcePage
    :title="incident?.spec?.title || name"
    kind="Incident"
    :loaded="loaded && !!incident"
    :loading="loading"
    :error="error"
    :stale="!!incident && !!error"
    retryable
    @retry="load"
  >
    <template v-if="incident" #status>
      <div class="oc-inline-actions">
        <StatusBadge class="oc-sev-badge" :status="severity.toUpperCase()" :tone="severityTone(severity)" />
        <StatusBadge :status="phase" :tone="phaseTone(phase)" />
      </div>
    </template>
    <template #actions>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" :disabled="!incident" @click="ask">
        <MessageSquare :size="14" aria-hidden="true" /> Ask the assistant
      </button>
      <button v-if="incident && phase === 'Triggered'" class="k-btn k-btn--ghost" type="button" @click="openAction('ack')">
        Ack
      </button>
      <button v-if="incident && phase !== 'Resolved'" class="k-btn k-btn--ghost" type="button" @click="openAction('escalate')">
        Escalate
      </button>
      <button v-if="incident && phase !== 'Resolved'" class="k-btn k-btn--primary" type="button" @click="openAction('resolve')">
        Resolve
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="deleting || !incident" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" /> {{ deleting ? 'Deleting…' : 'Delete' }}
      </button>
    </template>

    <div class="oc-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />
      <InlineNotification v-if="actionError" tone="error" :message="actionError" dismissible @dismiss="actionError = ''" />

      <form v-if="actionMode" class="oc-action-panel" @submit.prevent="submitAction">
        <h3 class="oc-action-panel__title">
          {{ actionMode === 'ack' ? 'Acknowledge incident' : actionMode === 'escalate' ? 'Escalate incident' : 'Resolve incident' }}
        </h3>
        <label v-if="actionMode === 'escalate'" class="oc-field" for="det-esc-target">
          <span class="oc-field-label">Escalation target</span>
          <input id="det-esc-target" v-model="escalateTarget" class="k-input" placeholder="e.g. platform-lead" required />
        </label>
        <label class="oc-field" for="det-action-note">
          <span class="oc-field-label">{{ actionMode === 'resolve' ? 'Resolution note' : 'Note (optional)' }}</span>
          <textarea id="det-action-note" v-model="actionNote" class="k-input" rows="2" />
        </label>
        <label v-if="actionMode === 'resolve'" class="oc-field" for="det-pm-draft">
          <span class="oc-field-label">Postmortem draft (optional)</span>
          <textarea id="det-pm-draft" v-model="postmortemInput" class="k-input" rows="4" />
        </label>
        <div class="oc-action-panel__footer">
          <button class="k-btn k-btn--ghost" type="button" :disabled="actionSaving" @click="actionMode = null">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="actionSaving">
            {{ actionSaving ? 'Saving…' : 'Confirm' }}
          </button>
        </div>
      </form>

      <template v-if="incident">
        <ResourceSectionCard title="Details" description="Desired incident metadata and lifecycle status stored in kcp.">
          <dl class="oc-facts">
            <dt>Object name</dt><dd>{{ incident.metadata.name }}</dd>
            <dt>Service</dt><dd>{{ incident.spec?.service || '—' }}</dd>
            <dt>Connection</dt><dd>{{ incident.spec?.connectionRef || '—' }}</dd>
            <dt>External ID</dt><dd>{{ incident.spec?.externalID || '—' }}</dd>
            <dt>Affected edge</dt><dd>{{ incident.spec?.affectedEdge || '—' }}</dd>
            <dt>Summary</dt><dd>{{ incident.spec?.summary || '—' }}</dd>
            <dt>Acknowledged by</dt>
            <dd>
              <template v-if="incident.status?.acknowledgedBy">
                {{ incident.status.acknowledgedBy }}
                <template v-if="incident.status?.acknowledgedAt">
                  (<ResourceTimestamp :value="incident.status.acknowledgedAt" label="Acknowledged" />)
                </template>
              </template>
              <template v-else>—</template>
            </dd>
            <dt>Resolved by</dt>
            <dd>
              <template v-if="incident.status?.resolvedBy">
                {{ incident.status.resolvedBy }}
                <template v-if="incident.status?.resolvedAt">
                  (<ResourceTimestamp :value="incident.status.resolvedAt" label="Resolved" />)
                </template>
              </template>
              <template v-else>—</template>
            </dd>
          </dl>
        </ResourceSectionCard>

        <ResourceSectionCard title="Timeline" description="Audit history stored in the workspace-scoped incident_timeline table.">
          <InlineNotification v-if="timelineError" tone="warning" :message="`Timeline unavailable: ${timelineError}`" />
          <p v-else-if="!timelineLoaded" class="oc-empty-hint">Loading timeline…</p>
          <p v-else-if="events.length === 0" class="oc-empty-hint">No timeline events recorded yet.</p>
          <ul v-else class="oc-timeline">
            <li v-for="ev in events" :key="ev.id" class="oc-timeline-item">
              <div class="oc-timeline-item__meta">
                <span class="k-badge">{{ ev.eventType }}</span>
                <span class="oc-timeline-item__actor">{{ ev.actor }}</span>
                <ResourceTimestamp :value="ev.createdAt" label="Recorded" />
              </div>
              <p class="oc-timeline-item__msg">{{ ev.message }}</p>
            </li>
          </ul>

          <form class="oc-note-form" @submit.prevent="submitNote">
            <label class="oc-field" for="inc-note-composer">
              <span class="oc-field-label">Add a timeline note</span>
              <textarea id="inc-note-composer" v-model="noteText" class="k-input" rows="2" placeholder="Record investigation findings, mitigation steps, or handoff context…" />
            </label>
            <div class="oc-action-panel__footer">
              <button class="k-btn k-btn--primary" type="submit" :disabled="noteSaving || !noteText.trim()">
                {{ noteSaving ? 'Posting…' : 'Add note' }}
              </button>
            </div>
          </form>
        </ResourceSectionCard>

        <ResourceSectionCard title="Postmortem draft" description="Generated by the assistant or attached during resolution.">
          <pre v-if="incident.status?.postmortemDraft" class="oc-postmortem">{{ incident.status.postmortemDraft }}</pre>
          <p v-else class="oc-empty-hint">No postmortem draft yet. Resolve with a draft or click "Ask the assistant" to generate one.</p>
        </ResourceSectionCard>

        <ConditionsPanel
          :conditions="incident.status?.conditions ?? []"
          :generation="incident.metadata.generation"
          :observed-generation="incident.status?.observedGeneration"
          empty-text="Waiting for controller reconciliation."
        />
      </template>
    </div>
  </ResourcePage>
</template>
