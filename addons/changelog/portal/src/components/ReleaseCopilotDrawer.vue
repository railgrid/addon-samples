<script setup lang="ts">
import AgentPicker from '@portal/agentkit/AgentPicker.vue'
import AgentSessionPicker from '@portal/agentkit/AgentSessionPicker.vue'
import AgentThread from '@portal/agentkit/AgentThread.vue'
import { useAgentThread, useWorkspaceAgents } from '@portal/agentkit/thread'
import { Bot, Sparkles, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted } from 'vue'
import type { ChangelogContext } from '../context'

const props = defineProps<{
  ctx: ChangelogContext
  agentsAvailable: boolean
  subjectTitle?: string
  subjectName?: string
  contextSummary?: string
}>()

const emit = defineEmits<{ close: [] }>()

const workspaceAgents = useWorkspaceAgents(() => props.ctx)
const thread = useAgentThread(() => props.ctx, {
  agent: workspaceAgents.selectedName,
  autoSelectLatest: true,
  returnTo: () => props.ctx?.subPath,
})

const displayTitle = computed(() => props.subjectTitle || 'Release Comms')
const starterPrompts = computed(() => {
  if (props.subjectName) {
    return [
      {
        label: 'Polish launch copy',
        prompt: `Rewrite ReleaseNote "${props.subjectName}" (${displayTitle.value}) into crisp, customer-facing LaunchNotes copy with a one-line summary and scannable highlights.`,
      },
      {
        label: 'Write Worksuite launch brief',
        prompt: `Prepare an internal GTM Launch Announcement brief for "${props.subjectName}" including audience, key benefits, rollout risks, and checklist.`,
      },
      {
        label: 'Draft social & email teaser',
        prompt: `Generate a 3-bullet subscriber email digest blurb and a short release announcement post for "${props.subjectName}".`,
      },
    ]
  }
  return [
    {
      label: 'Draft release from merged PRs',
      prompt: 'Inspect workspace pull requests with list_workspace_prs and propose a categorized draft ReleaseNote (dryRun: true first).',
    },
    {
      label: 'Analyze top engagement',
      prompt: 'Call get_changelog_engagement and summarize our highest-performing releases, reaction sentiment, and subscriber reach by product area.',
    },
    {
      label: 'Monthly digest summary',
      prompt: 'List recent published release notes and compose an executive monthly changelog digest for customers.',
    },
  ]
})

function runStarter(prompt: string): void {
  void thread.send(prompt)
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape') emit('close')
}

onMounted(() => window.addEventListener('keydown', onKeydown))
onBeforeUnmount(() => window.removeEventListener('keydown', onKeydown))
</script>

<template>
  <div class="cl-drawer-backdrop" @click="emit('close')" />
  <aside class="cl-drawer" role="dialog" aria-modal="true" aria-label="Release Comms Copilot">
    <div class="cl-drawer-header">
      <div class="cl-row-sm">
        <Sparkles :size="15" class="cl-icon-accent" aria-hidden="true" />
        <h2 class="cl-drawer-title">Release Comms Copilot</h2>
      </div>
      <button type="button" class="k-btn k-btn--ghost" aria-label="Close Release Comms Copilot" @click="emit('close')">
        <X :size="14" aria-hidden="true" />
      </button>
    </div>

    <div v-if="agentsAvailable" class="cl-drawer-toolbar">
      <AgentPicker
        v-model="workspaceAgents.selectedName.value"
        :agents="workspaceAgents.agents.value"
        :loading="workspaceAgents.loading.value"
        align="start"
      />
      <AgentSessionPicker :thread="thread" align="end" />
    </div>

    <div v-if="!agentsAvailable" class="cl-drawer-empty">
      <Bot :size="26" class="cl-icon-muted" aria-hidden="true" />
      <h3 class="cl-drawer-empty-title">Agents add-on not connected</h3>
      <p class="cl-drawer-empty-desc">
        Bind the Railgrid <strong>Agents</strong> add-on in this workspace to launch the Release Comms Copilot pre-seeded with the embedded <code>release-comms</code> skill.
      </p>
    </div>

    <div v-else class="cl-drawer-body">
      <AgentThread
        :thread="thread"
        :framed="false"
        :hide-host-overlay="true"
        placeholder="Ask to draft notes from PRs, tune copy, or analyze adoption…"
        empty-title="Release Comms Copilot"
        :empty-description="contextSummary || `Context ready for ${displayTitle}`"
      >
        <template #empty="{ busy }">
          <div class="k-ai-thread__empty">
            <h3 class="k-ai-thread__empty-title">{{ displayTitle }}</h3>
            <p class="cl-drawer-empty-desc" style="max-width: 34ch; margin: 0 auto 12px;">
              Grounded in live changelog metrics, Code PRs, and the bundled <code>release-comms</code> playbook.
            </p>
            <div class="k-ai-chip-row k-ai-chip-row--centered">
              <button
                v-for="item in starterPrompts"
                :key="item.label"
                type="button"
                class="k-ai-chip"
                :disabled="busy || !workspaceAgents.selectedName.value"
                @click="runStarter(item.prompt)"
              >
                {{ item.label }}
              </button>
            </div>
          </div>
        </template>
        <template #composer-before="{ busy }">
          <div v-if="thread.messages.value.length" class="k-ai-chip-row">
            <button
              type="button"
              class="k-ai-chip"
              :disabled="busy"
              @click="runStarter(`Should we publish a Worksuite Launch Announcement for ${subjectName || 'our latest release'}?`)"
            >
              Launch checklist
            </button>
          </div>
        </template>
      </AgentThread>
    </div>
  </aside>
</template>
