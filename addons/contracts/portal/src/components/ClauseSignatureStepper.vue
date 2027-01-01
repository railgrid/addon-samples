<script setup lang="ts">
import { Ban, CheckCircle2, FileCheck2, FileText, Lock, PenTool, ShieldCheck } from 'lucide-vue-next'
import { computed } from 'vue'
import { shortHash, type AgreementState, type SignerSpec } from '../addon'
import type { ContractClauseItem } from '../lib/railgridIntegrations'

const props = defineProps<{
  state: AgreementState | string
  signers: SignerSpec[]
  signedEmails: Set<string>
  documentSHA256?: string
  redlineDoc?: string
  chainValid?: boolean
  clauses: ContractClauseItem[]
}>()

const emit = defineEmits<{
  'jump-body': []
  'open-redline': []
}>()

interface StepItem {
  id: string
  label: string
  meta: string
  status: 'done' | 'current' | 'upcoming'
  icon: 'draft' | 'redline' | 'sent' | 'sign' | 'executed'
}

const steps = computed<StepItem[]>(() => {
  const st = props.state || 'draft'
  const signedCount = props.signedEmails.size
  const totalSigners = props.signers.length
  const hasRedline = Boolean(props.redlineDoc)
  const sentOrBeyond = st === 'sent' || st === 'partially_signed' || st === 'signed' || st === 'expired'
  const signedComplete = st === 'signed' || st === 'expired'

  return [
    {
      id: 'draft',
      label: 'Draft & Clauses',
      meta: props.clauses.length > 0 ? `${props.clauses.length} clauses` : 'Drafting',
      status: st === 'draft' ? 'current' : 'done',
      icon: 'draft',
    },
    {
      id: 'redline',
      label: 'Redline Review',
      meta: hasRedline ? 'Worksuite synced' : sentOrBeyond ? 'Approved' : 'Optional',
      status: hasRedline || sentOrBeyond ? 'done' : st === 'draft' ? 'upcoming' : 'done',
      icon: 'redline',
    },
    {
      id: 'sent',
      label: 'Hash Frozen',
      meta: props.documentSHA256 ? shortHash(props.documentSHA256, 8) : 'Pending send',
      status: st === 'sent' ? 'current' : sentOrBeyond ? 'done' : 'upcoming',
      icon: 'sent',
    },
    {
      id: 'signing',
      label: 'Signatures',
      meta: `${signedCount}/${totalSigners} signed`,
      status: signedComplete ? 'done' : st === 'partially_signed' || st === 'sent' ? 'current' : 'upcoming',
      icon: 'sign',
    },
    {
      id: 'executed',
      label: st === 'expired' ? 'Expired Term' : 'Executed',
      meta: signedComplete ? (props.chainValid !== false ? 'Chain verified' : 'Chain broken') : 'Awaiting all',
      status: signedComplete ? 'done' : 'upcoming',
      icon: 'executed',
    },
  ]
})

function clauseTone(area: ContractClauseItem['riskArea']): string {
  switch (area) {
    case 'liability':
      return 'ct-pill--danger'
    case 'renewal':
      return 'ct-pill--warning'
    case 'security':
      return 'ct-pill--sky'
    case 'payment':
      return 'ct-pill--success'
    default:
      return ''
  }
}

function clauseTagLabel(area: ContractClauseItem['riskArea']): string {
  switch (area) {
    case 'liability':
      return 'Liability'
    case 'renewal':
      return 'Renewal'
    case 'security':
      return 'Security'
    case 'payment':
      return 'Commercial'
    default:
      return 'Clause'
  }
}
</script>

<template>
  <section class="ct-card ct-stepper-card" aria-label="Clause and Signature Lifecycle Stepper">
    <div v-if="state === 'voided'" class="ct-banner ct-banner--danger">
      <span class="ct-notice"><Ban :size="14" aria-hidden="true" /> This agreement has been voided and cannot accept further signatures or renewals.</span>
    </div>
    <ol v-else class="ct-stepper-5">
      <li
        v-for="step in steps"
        :key="step.id"
        class="ct-step-node"
        :class="`ct-step-node--${step.status}`"
      >
        <div class="ct-step-node__top">
          <FileText v-if="step.icon === 'draft'" :size="13" aria-hidden="true" />
          <FileCheck2 v-else-if="step.icon === 'redline'" :size="13" aria-hidden="true" />
          <Lock v-else-if="step.icon === 'sent'" :size="13" aria-hidden="true" />
          <PenTool v-else-if="step.icon === 'sign'" :size="13" aria-hidden="true" />
          <ShieldCheck v-else-if="step.status === 'done'" :size="13" aria-hidden="true" />
          <CheckCircle2 v-else :size="13" aria-hidden="true" />
          <span class="ct-step-node__label">{{ step.label }}</span>
        </div>
        <span class="ct-step-node__meta ct-tabular">{{ step.meta }}</span>
      </li>
    </ol>

    <div v-if="clauses.length > 0" class="ct-clause-strip">
      <div class="ct-clause-strip__head">
        <span class="ct-clause-strip__title">Detected Clauses ({{ clauses.length }})</span>
        <div class="ct-header-actions">
          <button type="button" class="k-btn k-btn--text ct-btn-xs" @click="emit('jump-body')">
            Inspect full text
          </button>
          <button type="button" class="k-btn k-btn--ghost ct-btn-xs" @click="emit('open-redline')">
            <FileCheck2 :size="12" aria-hidden="true" />
            Publish Redline &rarr; Worksuite
          </button>
        </div>
      </div>
      <div class="ct-clause-chips">
        <button
          v-for="clause in clauses"
          :key="clause.id"
          type="button"
          class="ct-clause-chip"
          :title="clause.snippet || clause.title"
          @click="emit('jump-body')"
        >
          <span class="ct-clause-chip__idx ct-tabular">{{ clause.index }}</span>
          <span class="ct-clause-chip__name">{{ clause.title }}</span>
          <span class="ct-pill" :class="clauseTone(clause.riskArea)">{{ clauseTagLabel(clause.riskArea) }}</span>
        </button>
      </div>
    </div>
  </section>
</template>
