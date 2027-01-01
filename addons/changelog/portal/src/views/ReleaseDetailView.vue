<script setup lang="ts">
import { confirmDialog } from '@portal/portalkit/confirm'
import { useToast } from '@portal/portalkit/toast'
import {
  AlertCircle,
  ArrowLeft,
  Download,
  Eye,
  FileText,
  FlaskConical,
  GitPullRequest,
  MessageSquareHeart,
  Pencil,
  Pin,
  Sparkles,
  Trash2,
} from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import {
  audienceLabel,
  categoryLabel,
  emptyReactions,
  formatShortDate,
  pluralize,
  renderMarkdown,
  stateLabel,
  type AnnouncementDocResult,
  type IntegrationsResponse,
  type ProductArea,
  type ReactionEmoji,
  type ReactionSummary,
  type ReleaseNote,
} from '../addon'
import { errorMessage, type ChangelogAPI } from '../api'
import AnnouncementDocModal from '../components/AnnouncementDocModal.vue'
import CodePRPickerModal from '../components/CodePRPickerModal.vue'
import ReactionBar from '../components/ReactionBar.vue'
import ReleaseNoteModal from '../components/ReleaseNoteModal.vue'
import type { ChangelogContext } from '../context'
import { buildReleaseMarkdown, downloadTextFile } from '../lib/export'
import {
  matchExperimentsToRelease,
  matchFeedbackToRelease,
  matchPRsToRelease,
  type CompanionIntegrations,
} from '../lib/railgridIntegrations'
import { routePath } from '../routes'

const props = defineProps<{
  ctx: ChangelogContext
  api: ChangelogAPI
  name: string
  integrations: IntegrationsResponse | null
  companions: CompanionIntegrations
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const emit = defineEmits<{
  openCopilot: [subject: { name: string; title: string; summary?: string }]
}>()

const { toast } = useToast()
const loading = ref(true)
const error = ref('')
const rn = ref<ReleaseNote | null>(null)
const areas = ref<ProductArea[]>([])
const reactions = ref<ReactionSummary[]>(emptyReactions())
const viewCount = ref(0)
const reactionCount = ref(0)
const busyEmoji = ref<ReactionEmoji | null>(null)
const busyAction = ref(false)
const editOpen = ref(false)
const editSaving = ref(false)
const editError = ref('')

const docModalOpen = ref(false)
const docBusy = ref(false)
const docResult = ref<AnnouncementDocResult | null>(null)

const prModalOpen = ref(false)
const prModalSaving = ref(false)
const prModalError = ref('')

const renderedBody = computed(() => renderMarkdown(rn.value?.spec?.bodyMarkdown))
const engagementRate = computed(() => {
  if (viewCount.value <= 0 || reactionCount.value <= 0) return 0
  return Math.round((reactionCount.value / viewCount.value) * 1000) / 10
})
const areaName = computed(() => {
  const refName = rn.value?.spec?.productAreaRef
  if (!refName) return 'General'
  const match = areas.value.find(a => a.metadata.name === refName)
  return match?.spec?.displayName || refName
})

const subjectMeta = computed(() => ({
  name: rn.value?.metadata.name ?? props.name,
  title: rn.value?.spec?.title,
  tags: rn.value?.spec?.tags,
}))
const matchedPRs = computed(() => (rn.value ? matchPRsToRelease(subjectMeta.value, props.integrations) : []))
const matchedFeedback = computed(() => (rn.value ? matchFeedbackToRelease(subjectMeta.value, props.companions.feedback.items) : []))
const matchedExperiments = computed(() => (rn.value ? matchExperimentsToRelease(subjectMeta.value, props.companions.experiments.items) : []))
const hasCorrelations = computed(
  () => matchedPRs.value.length > 0 || matchedFeedback.value.length > 0 || matchedExperiments.value.length > 0,
)

async function load(recordView = false) {
  loading.value = true
  error.value = ''
  try {
    const [note, areaList, feedRes] = await Promise.all([
      props.api.getRelease(props.name),
      props.api.listAreas(),
      props.api.feed({ state: 'all', limit: 200 }),
    ])
    rn.value = note
    areas.value = areaList
    const entry = feedRes.items.find(i => i.name === props.name)
    reactions.value = entry?.reactions ?? emptyReactions()
    viewCount.value = entry?.viewCount ?? note.status?.viewCount ?? 0
    reactionCount.value = entry?.reactionCount ?? note.status?.reactionCount ?? 0

    if (recordView) {
      const rv = await props.api.recordView(props.name, 'console').catch(() => null)
      if (rv) viewCount.value = rv.viewCount
    }
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

async function onReact(emoji: ReactionEmoji) {
  busyEmoji.value = emoji
  try {
    const res = await props.api.react(props.name, emoji, 'toggle')
    reactions.value = res.reactions
    reactionCount.value = res.reactionCount
  } catch (err) {
    toast('error', `Reaction failed: ${errorMessage(err)}`)
  } finally {
    busyEmoji.value = null
  }
}

async function onTogglePublish() {
  if (!rn.value) return
  busyAction.value = true
  try {
    const res =
      rn.value.spec?.state === 'published'
        ? await props.api.unpublish(props.name)
        : await props.api.publish(props.name)
    rn.value = res.releaseNote
    toast('ok', res.releaseNote.spec?.state === 'published' ? 'Release published' : 'Moved to draft')
  } catch (err) {
    toast('error', `Action failed: ${errorMessage(err)}`)
  } finally {
    busyAction.value = false
  }
}

async function onTogglePin() {
  if (!rn.value || !rn.value.spec) return
  busyAction.value = true
  try {
    const nextPinned = !rn.value.spec.pinned
    rn.value = await props.api.updateRelease({
      ...rn.value,
      spec: { ...rn.value.spec, pinned: nextPinned },
    })
    toast('ok', nextPinned ? 'Release pinned' : 'Release unpinned')
  } catch (err) {
    toast('error', `Could not update pin: ${errorMessage(err)}`)
  } finally {
    busyAction.value = false
  }
}

async function onPublishAnnouncementDoc() {
  if (!rn.value) return
  docModalOpen.value = true
  docBusy.value = true
  docResult.value = null
  try {
    const res = await props.api.publishAnnouncementDoc(props.name, {
      linkedPRs: matchedPRs.value.map(p => p.displayName || p.name),
    })
    docResult.value = res
  } catch (err) {
    docModalOpen.value = false
    toast('error', `Could not prepare announcement doc: ${errorMessage(err)}`)
  } finally {
    docBusy.value = false
  }
}

async function onAppendPRs(markdown: string, prNames: string[]) {
  if (!rn.value || !rn.value.spec) return
  prModalSaving.value = true
  prModalError.value = ''
  try {
    const current = (rn.value.spec.bodyMarkdown || '').trim()
    const nextBody = current ? `${current}\n\n${markdown}` : markdown
    rn.value = await props.api.updateRelease({
      ...rn.value,
      spec: { ...rn.value.spec, bodyMarkdown: nextBody },
    })
    prModalOpen.value = false
    toast('ok', `Appended ${pluralize(prNames.length, 'PR')} into release notes.`)
  } catch (err) {
    prModalError.value = errorMessage(err)
  } finally {
    prModalSaving.value = false
  }
}

function exportMarkdown() {
  if (!rn.value) return
  const md = buildReleaseMarkdown(rn.value, {
    areaName: areaName.value,
    viewCount: viewCount.value,
    reactionCount: reactionCount.value,
  })
  downloadTextFile(`${rn.value.metadata.name}.md`, md, 'text/markdown;charset=utf-8')
  toast('ok', 'Downloaded release note Markdown.')
}

async function onSaveEdit(payload: ReleaseNote) {
  editSaving.value = true
  editError.value = ''
  try {
    rn.value = await props.api.updateRelease(payload)
    editOpen.value = false
    toast('ok', 'Release note updated')
  } catch (err) {
    editError.value = errorMessage(err)
  } finally {
    editSaving.value = false
  }
}

async function onDelete() {
  if (!rn.value) return
  const ok = await confirmDialog({
    title: 'Delete release note',
    message: `Delete "${rn.value.spec?.title || rn.value.metadata.name}" and its engagement history?`,
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  busyAction.value = true
  try {
    await props.api.removeRelease(rn.value.metadata.name, rn.value.metadata.uid)
    toast('ok', 'Release note deleted')
    props.go(routePath({ page: 'feed' }), undefined, { replace: true })
  } catch (err) {
    toast('error', `Delete failed: ${errorMessage(err)}`)
  } finally {
    busyAction.value = false
  }
}

onMounted(() => {
  void load(true)
})
</script>

<template>
  <div class="cl-stack">
    <div>
      <a
        :href="href(routePath({ page: 'feed' }))"
        class="k-btn k-btn--text"
        @click="go(routePath({ page: 'feed' }), $event)"
      >
        <ArrowLeft :size="14" aria-hidden="true" />
        <span>Back to feed</span>
      </a>
    </div>

    <div v-if="error" class="cl-notice cl-notice--error cl-notice--full">
      <AlertCircle :size="15" aria-hidden="true" />
      <span>{{ error }}</span>
    </div>

    <div v-if="loading" class="cl-empty">
      <p class="cl-empty__text">Loading release note…</p>
    </div>

    <template v-else-if="rn">
      <header class="cl-page-header">
        <div style="min-width: 0; flex: 1 1 auto;">
          <div class="cl-meta-row" style="margin-bottom: 6px;">
            <span v-if="rn.spec?.version" class="cl-version">{{ rn.spec.version }}</span>
            <span class="cl-badge cl-badge--accent">{{ categoryLabel(rn.spec?.category) }}</span>
            <span class="cl-badge" :class="rn.spec?.state === 'published' ? 'cl-badge--success' : ''">
              {{ stateLabel(rn.spec?.state) }}
            </span>
            <span v-if="rn.spec?.pinned" class="cl-badge cl-badge--accent">
              <Pin :size="11" aria-hidden="true" />
              <span>Pinned</span>
            </span>
          </div>
          <h1 class="cl-page-header__title">{{ rn.spec?.title || rn.metadata.name }}</h1>
          <p v-if="rn.spec?.summary" class="cl-page-header__subtitle">{{ rn.spec.summary }}</p>
        </div>

        <div class="cl-header-actions">
          <button type="button" class="k-btn k-btn--primary" :disabled="busyAction" @click="onTogglePublish">
            {{ rn.spec?.state === 'published' ? 'Unpublish' : 'Publish' }}
          </button>
          <button type="button" class="k-btn k-btn--ghost" @click="onPublishAnnouncementDoc">
            <FileText :size="14" aria-hidden="true" />
            <span>Publish Announcement</span>
          </button>
          <button type="button" class="k-btn k-btn--ghost" @click="prModalOpen = true">
            <GitPullRequest :size="14" aria-hidden="true" />
            <span>Pull PRs</span>
          </button>
          <button type="button" class="k-btn k-btn--ghost" @click="emit('openCopilot', { name: rn.metadata.name, title: rn.spec?.title || rn.metadata.name, summary: rn.spec?.summary })">
            <Sparkles :size="14" aria-hidden="true" />
            <span>Ask AI</span>
          </button>
          <button type="button" class="k-btn k-btn--ghost" aria-label="Export Markdown" @click="exportMarkdown">
            <Download :size="14" aria-hidden="true" />
            <span>.md</span>
          </button>
          <button type="button" class="k-btn k-btn--ghost" :disabled="busyAction" @click="onTogglePin">
            <Pin :size="14" aria-hidden="true" />
            <span>{{ rn.spec?.pinned ? 'Unpin' : 'Pin' }}</span>
          </button>
          <button type="button" class="k-btn k-btn--ghost" @click="editOpen = true">
            <Pencil :size="14" aria-hidden="true" />
            <span>Edit</span>
          </button>
          <button type="button" class="k-btn k-btn--danger" aria-label="Delete release note" :disabled="busyAction" @click="onDelete">
            <Trash2 :size="14" aria-hidden="true" />
          </button>
        </div>
      </header>

      <div class="cl-detail-grid">
        <article class="cl-card">
          <div
            v-if="renderedBody"
            class="cl-prose"
            v-html="renderedBody"
          ></div>
          <p v-else class="cl-summary">No markdown body provided yet. Click Edit or Pull PRs to write the announcement.</p>

          <div class="cl-card__footer">
            <ReactionBar :reactions="reactions" :busy-emoji="busyEmoji" @toggle="onReact" />
            <span class="cl-stat-inline">
              <Eye :size="13" aria-hidden="true" />
              <span>{{ pluralize(viewCount, 'view') }}</span>
            </span>
          </div>
        </article>

        <aside class="cl-stack-sm">
          <section class="cl-card">
            <h2 class="cl-card__title" style="font-size: 13px;">Engagement</h2>
            <div class="cl-detail-kpis">
              <div>
                <div class="cl-kpi-value" style="font-size: 18px;">{{ viewCount }}</div>
                <div class="cl-kpi-hint">Views</div>
              </div>
              <div>
                <div class="cl-kpi-value" style="font-size: 18px;">{{ reactionCount }}</div>
                <div class="cl-kpi-hint">Reactions</div>
              </div>
              <div>
                <div class="cl-kpi-value" style="font-size: 18px;">{{ engagementRate }}%</div>
                <div class="cl-kpi-hint">Rate</div>
              </div>
            </div>
          </section>

          <section v-if="hasCorrelations" class="cl-card">
            <h2 class="cl-card__title" style="font-size: 13px;">Connected Context</h2>
            <div class="cl-stack-sm">
              <div v-for="pr in matchedPRs.slice(0, 4)" :key="`pr-${pr.name}`" class="cl-corr-item">
                <GitPullRequest :size="13" class="cl-icon-sky" aria-hidden="true" />
                <span class="cl-corr-label">{{ pr.displayName || pr.name }}</span>
                <span class="cl-badge cl-badge--sky">{{ pr.status || 'open' }}</span>
              </div>
              <div v-for="fb in matchedFeedback.slice(0, 4)" :key="`fb-${fb.name}`" class="cl-corr-item">
                <MessageSquareHeart :size="13" class="cl-icon-accent" aria-hidden="true" />
                <span class="cl-corr-label">{{ fb.title }}</span>
                <span class="cl-badge cl-badge--accent">{{ fb.voteCount }} votes</span>
              </div>
              <div v-for="exp in matchedExperiments.slice(0, 4)" :key="`exp-${exp.name}`" class="cl-corr-item">
                <FlaskConical :size="13" class="cl-icon-success" aria-hidden="true" />
                <span class="cl-corr-label">{{ exp.displayName }}</span>
                <span class="cl-badge cl-badge--success">{{ exp.bestLiftPct || exp.state }}</span>
              </div>
            </div>
          </section>

          <section class="cl-card">
            <h2 class="cl-card__title" style="font-size: 13px;">Details</h2>
            <dl class="cl-facts">
              <dt>Resource</dt>
              <dd>{{ rn.metadata.name }}</dd>
              <dt>Product area</dt>
              <dd>{{ areaName }}</dd>
              <dt>Audience</dt>
              <dd>{{ audienceLabel(rn.spec?.audience) }}</dd>
              <dt>Author</dt>
              <dd>{{ rn.spec?.author || '—' }}</dd>
              <dt>Published</dt>
              <dd>{{ formatShortDate(rn.spec?.publishedAt || rn.metadata.creationTimestamp) }}</dd>
              <dt>Tags</dt>
              <dd>
                <div v-if="rn.spec?.tags?.length" style="display: flex; gap: 4px; flex-wrap: wrap;">
                  <span v-for="t in rn.spec.tags" :key="t" class="cl-badge">{{ t }}</span>
                </div>
                <span v-else>—</span>
              </dd>
            </dl>
          </section>
        </aside>
      </div>

      <ReleaseNoteModal
        :open="editOpen"
        :areas="areas"
        :initial="rn"
        :saving="editSaving"
        :error="editError"
        @close="editOpen = false"
        @save="onSaveEdit"
      />

      <AnnouncementDocModal
        :open="docModalOpen"
        :ctx="ctx"
        :release-name="rn.metadata.name"
        :result="docResult"
        :busy="docBusy"
        @close="docModalOpen = false"
      />

      <CodePRPickerModal
        :open="prModalOpen"
        :integrations="integrations"
        :areas="areas"
        mode="append"
        :saving="prModalSaving"
        :error="prModalError"
        @close="prModalOpen = false"
        @append="onAppendPRs"
      />
    </template>
  </div>
</template>
