<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { isKubeNotFound } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  ArrowDown,
  ArrowUp,
  Building2,
  FileText,
  FlaskConical,
  GitPullRequest,
  Kanban,
  ShieldCheck,
  Sparkles,
  Trash2,
  Workflow,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import {
  STATUS_OPTIONS,
  formatARR,
  statusBadgeLabel,
  type Comment,
  type FeatureRequest,
  type IntegrationsResponse,
  type PromoteFactoryResult,
  type RequestStatus,
  type Vote,
  type WorksuitePRDResult,
} from '../addon'
import { errorMessage, type FeedbackAPI } from '../api'
import FactoryPromoteModal from '../components/FactoryPromoteModal.vue'
import StrategistDrawer from '../components/StrategistDrawer.vue'
import WorksuitePRDModal from '../components/WorksuitePRDModal.vue'
import type { AssistantEvent, FeedbackContext } from '../context'
import {
  computeEnrichedVoteARR,
  emptyCompanions,
  fetchCompanionIntegrations,
  formatPriority,
  matchCodePRsToRequest,
  matchExperimentsToRequest,
  matchPlannerIssuesToRequest,
  publishFeedbackViewState,
  type CompanionIntegrations,
} from '../lib/railgridIntegrations'

const props = defineProps<{
  api: FeedbackAPI
  ctx: FeedbackContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const request = ref<FeatureRequest | null>(null)
const votes = ref<Vote[]>([])
const comments = ref<Comment[]>([])
const integrations = ref<IntegrationsResponse | null>(null)
const companions = ref<CompanionIntegrations>(emptyCompanions())
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)

const nextStatus = ref<RequestStatus>('under-review')
const nextQuarter = ref('')
const transitioning = ref(false)
const deleting = ref(false)

const voteAccount = ref('')
const voteEmail = ref('')
const voteARRDollars = ref('')
const voting = ref(false)

const commentAuthor = ref('')
const commentBody = ref('')
const commentOfficial = ref(false)
const commenting = ref(false)

const drawerOpen = ref(false)
const prdOpen = ref(false)
const prdBusy = ref(false)
const prdResult = ref<WorksuitePRDResult | null>(null)

const factoryOpen = ref(false)
const factoryBusy = ref(false)
const factoryResult = ref<PromoteFactoryResult | null>(null)

async function load() {
  loading.value = true
  try {
    const fr = await props.api.getRequest(props.name)
    request.value = fr
    nextStatus.value = fr.spec?.status || 'under-review'
    nextQuarter.value = fr.spec?.targetQuarter || ''
    const [vRes, cRes] = await Promise.all([
      props.api.votes({ requestUID: fr.metadata.uid, request: fr.metadata.name }),
      props.api.comments({ requestUID: fr.metadata.uid, request: fr.metadata.name }),
    ])
    votes.value = vRes.votes
    comments.value = cRes.comments
    error.value = null
    publishFeedbackViewState(props.ctx, 'detail', { request: fr.metadata.name })
  } catch (e) {
    error.value = isKubeNotFound(e) ? `FeatureRequest "${props.name}" was not found in this workspace.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

async function loadIntegrations() {
  const [plat, comp] = await Promise.all([
    props.api.integrations().catch(() => null),
    fetchCompanionIntegrations(props.ctx),
  ])
  integrations.value = plat
  companions.value = comp
}

void load()
void loadIntegrations()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchRequests(props.name)] }), load)
onBeforeUnmount(() => props.ctx.publishViewState?.(null))

const citedHere = computed(() => props.cited?.name === props.name)
watch(() => props.cited, event => { if (event?.name === props.name) void load() })

const crmEnrichment = computed(() =>
  computeEnrichedVoteARR(votes.value, companions.value.crm.accounts, companions.value.crm.contacts),
)
const effectiveARRCents = computed(() =>
  crmEnrichment.value.crmEnriched
    ? crmEnrichment.value.totalArrCents
    : votes.value.reduce((acc, v) => acc + (v.arrCents || 0), 0),
)
const effectivePriority = computed(() => formatPriority(votes.value.length, effectiveARRCents.value))

const linkedExperiments = computed(() =>
  request.value && companions.value.experiments.available
    ? matchExperimentsToRequest({ name: request.value.metadata.name, tags: request.value.spec?.tags }, companions.value.experiments.items)
    : [],
)
const linkedPRs = computed(() =>
  request.value
    ? matchCodePRsToRequest({ name: request.value.metadata.name, tags: request.value.spec?.tags }, integrations.value)
    : [],
)
const linkedIssues = computed(() =>
  request.value
    ? matchPlannerIssuesToRequest({ name: request.value.metadata.name, tags: request.value.spec?.tags }, integrations.value)
    : [],
)

const factoryPipelines = computed(() => integrations.value?.integrations?.factory?.items ?? [])
const agentsAvailable = computed(() => !!integrations.value?.integrations?.agents?.available)

async function openPRDModal() {
  prdOpen.value = true
  prdBusy.value = true
  prdResult.value = null
  try {
    prdResult.value = await props.api.createPRDDoc(props.name, {})
  } catch (e) {
    toast('error', errorMessage(e))
    prdOpen.value = false
  } finally {
    prdBusy.value = false
  }
}

function openFactoryModal() {
  factoryResult.value = null
  factoryOpen.value = true
}

async function submitFactoryPromote(payload: { pipelineRef?: string; title?: string; notes?: string }) {
  factoryBusy.value = true
  try {
    factoryResult.value = await props.api.promoteToFactory(props.name, payload)
    if (factoryResult.value.created) {
      toast('ok', `Created Draft WorkItem "${factoryResult.value.workItemRef}".`)
    }
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    factoryBusy.value = false
  }
}

async function castVote() {
  voting.value = true
  try {
    const parsedDollars = Number(voteARRDollars.value || '0')
    const arrCents = Number.isFinite(parsedDollars) && parsedDollars > 0 ? Math.round(parsedDollars * 100) : 0
    const voterEmail = voteEmail.value.trim() || undefined
    await props.api.vote(props.name, {
      voterId: voterEmail,
      voterEmail,
      accountName: voteAccount.value.trim() || undefined,
      arrCents,
    })
    toast('ok', 'Vote recorded.')
    voteAccount.value = ''
    voteEmail.value = ''
    voteARRDollars.value = ''
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    voting.value = false
  }
}

async function removeVote(voterId?: string) {
  voting.value = true
  try {
    const res = await props.api.unvote(props.name, voterId ? { voterId } : {})
    toast(res.removed ? 'info' : 'error', res.removed ? 'Vote removed.' : 'No matching vote found for that voter.')
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    voting.value = false
  }
}

async function submitComment() {
  const body = commentBody.value.trim()
  if (!body) return
  commenting.value = true
  try {
    await props.api.comment(props.name, {
      author: commentAuthor.value.trim() || undefined,
      body,
      isOfficial: commentOfficial.value,
    })
    commentBody.value = ''
    toast('ok', 'Comment posted.')
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    commenting.value = false
  }
}

async function applyTransition() {
  transitioning.value = true
  try {
    await props.api.transition(props.name, {
      status: nextStatus.value,
      targetQuarter: nextQuarter.value.trim() || undefined,
    })
    toast('ok', `Status updated to ${statusBadgeLabel(nextStatus.value)}.`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    transitioning.value = false
  }
}

async function destroy() {
  const ok = await confirmDialog({
    title: 'Delete feature request?',
    message: `Delete "${request.value?.spec?.title || props.name}"? Its votes and comments will be removed via finalizer.`,
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  deleting.value = true
  try {
    await props.api.deleteRequest(props.name, request.value?.metadata.uid)
    toast('info', `Deleted "${props.name}".`)
    props.go('leaderboard', undefined, { replace: true })
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    deleting.value = false
  }
}

function tierChipClass(tier: string): string {
  if (tier === 'enterprise') return 'fb-chip fb-chip--enterprise'
  if (tier === 'mid-market') return 'fb-chip fb-chip--sky'
  return 'fb-chip'
}
</script>

<template>
  <ResourceBackLink :href="href('leaderboard') ?? ''" @back="go('leaderboard', $event)">Leaderboard</ResourceBackLink>
  <ResourcePage
    :title="request?.spec?.title || name"
    kind="FeatureRequest"
    :loaded="loaded && !!request"
    :loading="loading"
    :error="error"
    :stale="!!request && !!error"
    retryable
    @retry="load"
  >
    <template v-if="request" #status>
      <StatusBadge :status="statusBadgeLabel(request.spec?.status)" />
    </template>
    <template #actions>
      <button class="k-btn k-btn--ghost" type="button" :disabled="!request" @click="openPRDModal">
        <FileText :size="14" aria-hidden="true" /> Generate PRD
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="!request" @click="openFactoryModal">
        <Workflow :size="14" aria-hidden="true" /> Promote to Factory
      </button>
      <button class="k-btn k-btn--primary" type="button" :disabled="!request" @click="drawerOpen = true">
        <Sparkles :size="14" aria-hidden="true" /> Product Strategist
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="deleting || !request" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" /> {{ deleting ? 'Deleting…' : 'Delete' }}
      </button>
    </template>

    <div class="fb-stack">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />

      <div v-if="request" class="fb-detail-grid">
        <div class="fb-stack">
          <ResourceSectionCard title="Overview" :description="request.spec?.boardRef ? `Board: ${request.spec.boardRef}` : undefined">
            <p style="margin: 0 0 12px; font-size: 14px; color: var(--color-text-primary, #14152a); white-space: pre-wrap;">
              {{ request.spec?.description || 'No description provided.' }}
            </p>
            <div class="fb-meta">
              <span v-if="request.spec?.category" class="fb-chip">{{ request.spec.category }}</span>
              <span v-if="request.spec?.targetQuarter" class="fb-chip fb-chip--warning fb-tabular">{{ request.spec.targetQuarter }}</span>
              <span v-for="tag in request.spec?.tags ?? []" :key="tag" class="fb-chip">#{{ tag }}</span>
              <span v-if="request.spec?.authorName">Submitted by {{ request.spec.authorName }}</span>
            </div>
          </ResourceSectionCard>

          <ResourceSectionCard
            title="Linked Experiments, Code PRs & Issues"
            description="Auto-matched across bound Railgrid add-ons by request slug and tags."
          >
            <div v-if="linkedExperiments.length === 0 && linkedPRs.length === 0 && linkedIssues.length === 0" class="fb-kanban-empty">
              No matching experiments, pull requests, or Planner issues detected yet.
            </div>
            <div v-else class="fb-linked-list">
              <div v-for="exp in linkedExperiments" :key="`exp-${exp.name}`" class="fb-linked-row">
                <div class="fb-row" style="gap: 8px; min-width: 0;">
                  <FlaskConical :size="14" class="fb-icon-sky" aria-hidden="true" />
                  <div style="min-width: 0;">
                    <div class="fb-linked-title">{{ exp.displayName }}</div>
                    <div class="fb-linked-sub">{{ exp.name }} · {{ exp.state }}</div>
                  </div>
                </div>
                <div class="fb-row fb-tabular" style="gap: 6px;">
                  <span v-if="exp.bestLiftPct" class="fb-chip" :class="exp.significant ? 'fb-chip--success' : ''">
                    {{ exp.bestLiftPct }}
                  </span>
                  <span class="fb-chip fb-chip--sky">Experiment</span>
                </div>
              </div>

              <div v-for="pr in linkedPRs" :key="`pr-${pr.name}`" class="fb-linked-row">
                <div class="fb-row" style="gap: 8px; min-width: 0;">
                  <GitPullRequest :size="14" class="fb-icon-accent" aria-hidden="true" />
                  <div style="min-width: 0;">
                    <div class="fb-linked-title">{{ pr.displayName || pr.name }}</div>
                    <div class="fb-linked-sub">{{ pr.subtitle || pr.meta?.repositoryRef || pr.name }}</div>
                  </div>
                </div>
                <div class="fb-row fb-tabular" style="gap: 6px;">
                  <span v-if="pr.meta?.number && pr.meta.number !== '0'" class="fb-chip">#{{ pr.meta.number }}</span>
                  <span class="fb-chip fb-chip--accent">{{ pr.status || 'open' }}</span>
                </div>
              </div>

              <div v-for="iss in linkedIssues" :key="`iss-${iss.name}`" class="fb-linked-row">
                <div class="fb-row" style="gap: 8px; min-width: 0;">
                  <Kanban :size="14" class="fb-icon-muted" aria-hidden="true" />
                  <div style="min-width: 0;">
                    <div class="fb-linked-title">{{ iss.displayName || iss.name }}</div>
                    <div class="fb-linked-sub">{{ iss.subtitle || iss.name }}</div>
                  </div>
                </div>
                <span class="fb-chip">{{ iss.status || 'issue' }}</span>
              </div>
            </div>
          </ResourceSectionCard>

          <ResourceSectionCard title="Discussion" :description="`${comments.length} comment${comments.length === 1 ? '' : 's'}`">
            <div class="fb-stack">
              <div v-if="comments.length === 0" class="fb-kanban-empty">No comments yet. Start the discussion below.</div>
              <div v-else class="fb-comment-list">
                <article
                  v-for="c in comments"
                  :key="c.id"
                  class="fb-comment"
                  :class="{ 'fb-comment--official': c.isOfficial }"
                >
                  <div class="fb-comment-head">
                    <div class="fb-row">
                      <span class="fb-comment-author">{{ c.author }}</span>
                      <span v-if="c.isOfficial" class="fb-chip fb-chip--accent">
                        <ShieldCheck :size="11" aria-hidden="true" /> Official Team
                      </span>
                    </div>
                    <ResourceTimestamp :value="c.createdAt" label="Posted" />
                  </div>
                  <p class="fb-comment-body">{{ c.body }}</p>
                </article>
              </div>

              <form class="fb-stack" style="border-top: 1px solid var(--color-border-subtle, #e7e6f1); padding-top: 12px;" @submit.prevent="submitComment">
                <div class="fb-form-grid">
                  <div class="fb-field">
                    <label class="fb-field-label" for="c-author">Author (optional)</label>
                    <input id="c-author" v-model="commentAuthor" class="k-input" placeholder="Your name or team" />
                  </div>
                  <div class="fb-field" style="justify-content: flex-end;">
                    <label class="fb-row" style="font-size: 13px; color: var(--color-text-secondary, #454866); cursor: pointer;">
                      <input v-model="commentOfficial" type="checkbox" />
                      Mark as Official Team reply
                    </label>
                  </div>
                </div>
                <div class="fb-field">
                  <label class="fb-field-label" for="c-body">Comment</label>
                  <textarea id="c-body" v-model="commentBody" class="k-input" rows="3" placeholder="Share context, timeline updates, or questions…" required />
                </div>
                <div class="fb-row" style="justify-content: flex-end;">
                  <button class="k-btn k-btn--primary" type="submit" :disabled="commenting || !commentBody.trim()">
                    {{ commenting ? 'Posting…' : 'Post Comment' }}
                  </button>
                </div>
              </form>
            </div>
          </ResourceSectionCard>
        </div>

        <div class="fb-stack">
          <ResourceSectionCard title="Priority & Status">
            <dl class="fb-facts fb-tabular" style="margin-bottom: 14px;">
              <dt>Priority Score</dt>
              <dd><strong class="fb-score-value">{{ effectivePriority }}</strong></dd>
              <dt>Votes</dt>
              <dd>{{ votes.length }}</dd>
              <dt>ARR Impact</dt>
              <dd>
                <strong class="fb-arr-value">{{ formatARR(effectiveARRCents) }}</strong>
                <span v-if="crmEnrichment.crmEnriched" class="fb-chip fb-chip--enterprise" style="margin-left: 6px;">CRM</span>
              </dd>
            </dl>
            <form class="fb-stack" @submit.prevent="applyTransition">
              <div class="fb-field">
                <label class="fb-field-label">Lifecycle Status</label>
                <FormSelect v-model="nextStatus" :options="STATUS_OPTIONS" />
              </div>
              <div class="fb-field">
                <label class="fb-field-label" for="d-quarter">Target Quarter</label>
                <input id="d-quarter" v-model="nextQuarter" class="k-input" placeholder="Q1 2027" />
              </div>
              <button class="k-btn k-btn--ghost" type="submit" :disabled="transitioning">
                {{ transitioning ? 'Updating…' : 'Save Status' }}
              </button>
            </form>
          </ResourceSectionCard>

          <ResourceSectionCard title="Cast / Update Vote" description="Votes are deduplicated per voter ID/email.">
            <form class="fb-stack" @submit.prevent="castVote">
              <div class="fb-field">
                <label class="fb-field-label" for="v-account">Account Name</label>
                <input id="v-account" v-model="voteAccount" class="k-input" placeholder="Acme Corp" />
              </div>
              <div class="fb-field">
                <label class="fb-field-label" for="v-email">Voter Email / ID</label>
                <input id="v-email" v-model="voteEmail" class="k-input" placeholder="Defaults to your identity" />
              </div>
              <div class="fb-field">
                <label class="fb-field-label" for="v-arr">Account ARR (USD)</label>
                <input id="v-arr" v-model="voteARRDollars" class="k-input" type="number" min="0" step="1000" placeholder="50000" />
              </div>
              <div class="fb-row">
                <button class="k-btn k-btn--primary" type="submit" :disabled="voting" style="flex: 1;">
                  <ArrowUp :size="14" aria-hidden="true" /> Upvote
                </button>
                <button class="k-btn k-btn--ghost" type="button" :disabled="voting" @click="removeVote(voteEmail.trim() || undefined)">
                  <ArrowDown :size="14" aria-hidden="true" /> Unvote
                </button>
              </div>
            </form>
          </ResourceSectionCard>

          <ResourceSectionCard
            title="Voter CRM ARR Breakdown"
            :description="crmEnrichment.crmEnriched ? `${votes.length} voters · live CRM enriched` : `${votes.length} unique voter${votes.length === 1 ? '' : 's'}`"
          >
            <p v-if="votes.length === 0" class="fb-kanban-empty">No votes yet.</p>
            <table v-else class="k-table fb-tabular" style="width: 100%;">
              <thead>
                <tr>
                  <th>Voter / Account</th>
                  <th style="text-align: right;">ARR</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                <tr v-for="v in votes" :key="v.voterId">
                  <td>
                    <div class="fb-row" style="gap: 5px;">
                      <span style="font-weight: 500; font-size: 13px;">{{ crmEnrichment.matchesByVoter[v.voterId]?.account.displayName || v.accountName || v.voterId }}</span>
                      <span
                        v-if="crmEnrichment.matchesByVoter[v.voterId]"
                        :class="tierChipClass(crmEnrichment.matchesByVoter[v.voterId].account.tier)"
                      >
                        <Building2 :size="10" aria-hidden="true" />
                        {{ crmEnrichment.matchesByVoter[v.voterId].account.tier }}
                      </span>
                    </div>
                    <div v-if="v.voterEmail" style="font-size: 11px; color: var(--color-text-muted, #60637b);">{{ v.voterEmail }}</div>
                  </td>
                  <td style="text-align: right;" class="fb-arr-value">
                    {{ formatARR(Math.max(v.arrCents || 0, crmEnrichment.matchesByVoter[v.voterId]?.account.arrCents || 0)) }}
                  </td>
                  <td style="text-align: right;">
                    <button
                      class="k-btn k-btn--text"
                      type="button"
                      :aria-label="`Remove vote by ${v.voterId}`"
                      @click="removeVote(v.voterId)"
                    >
                      <Trash2 :size="12" aria-hidden="true" />
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </ResourceSectionCard>
        </div>
      </div>
    </div>

    <WorksuitePRDModal
      v-model:open="prdOpen"
      :ctx="ctx"
      :request-name="name"
      :result="prdResult"
      :busy="prdBusy"
    />

    <FactoryPromoteModal
      v-model:open="factoryOpen"
      :request-title="request?.spec?.title || name"
      :pipelines="factoryPipelines"
      :busy="factoryBusy"
      :result="factoryResult"
      @submit="submitFactoryPromote"
    />

    <StrategistDrawer
      v-if="drawerOpen"
      :ctx="ctx"
      :agents-available="agentsAvailable"
      :subject-name="request?.metadata.name || name"
      :subject-title="request?.spec?.title || name"
      :context-summary="`${votes.length} votes · ${formatARR(effectiveARRCents)} ARR · priority ${effectivePriority}`"
      @close="drawerOpen = false"
    />
  </ResourcePage>
</template>
