<script setup lang="ts">
import { FlaskConical, GitPullRequest, LifeBuoy, TrendingUp } from 'lucide-vue-next'
import type { IntegrationsResponse } from '../addon'
import { formatCompactCurrencyCents, type CompanionSignals } from '../lib/railgridIntegrations'

defineProps<{
  signals: CompanionSignals | null
  integrations: IntegrationsResponse | null
}>()
</script>

<template>
  <section class="ok-signals-grid" aria-label="Live Railgrid Signals">
    <!-- CRM Signal -->
    <div :class="['ok-signal-card', signals?.crm.available ? 'ok-signal-card--live' : 'ok-signal-card--off']">
      <div class="ok-signal-card__head">
        <span class="ok-signal-card__label">
          <TrendingUp :size="14" class="ok-signal-icon ok-signal-icon--success" aria-hidden="true" />
          CRM Revenue
        </span>
        <span :class="['ok-badge', signals?.crm.available ? 'ok-badge--success' : '']">
          {{ signals?.crm.available ? 'Live' : 'Absent' }}
        </span>
      </div>
      <template v-if="signals?.crm.available">
        <div class="ok-signal-card__value ok-tabular">
          {{ formatCompactCurrencyCents(signals.crm.wonRevenueCents) }}
          <span class="ok-signal-card__unit">won</span>
        </div>
        <div class="ok-signal-card__sub ok-tabular">
          {{ formatCompactCurrencyCents(signals.crm.weightedPipelineCents) }} weighted pipe · {{ signals.crm.winRate }}% win rate
        </div>
      </template>
      <template v-else>
        <div class="ok-signal-card__empty">Connect addon-crm</div>
        <div class="ok-signal-card__sub">Pairs Won ARR with Revenue KRs</div>
      </template>
    </div>

    <!-- Helpdesk Signal -->
    <div :class="['ok-signal-card', signals?.helpdesk.available ? 'ok-signal-card--live' : 'ok-signal-card--off']">
      <div class="ok-signal-card__head">
        <span class="ok-signal-card__label">
          <LifeBuoy :size="14" class="ok-signal-icon ok-signal-icon--sky" aria-hidden="true" />
          Helpdesk Quality
        </span>
        <span :class="['ok-badge', signals?.helpdesk.available ? 'ok-badge--sky' : '']">
          {{ signals?.helpdesk.available ? 'Live' : 'Absent' }}
        </span>
      </div>
      <template v-if="signals?.helpdesk.available">
        <div class="ok-signal-card__value ok-tabular">
          {{ signals.helpdesk.slaAttainmentPct }}%
          <span class="ok-signal-card__unit">SLA</span>
        </div>
        <div class="ok-signal-card__sub ok-tabular">
          CSAT {{ signals.helpdesk.avgCSAT !== null ? `${signals.helpdesk.avgCSAT.toFixed(2)}/5` : '—' }} · {{ signals.helpdesk.openTickets }} open tickets
        </div>
      </template>
      <template v-else>
        <div class="ok-signal-card__empty">Connect addon-helpdesk</div>
        <div class="ok-signal-card__sub">Pairs SLA &amp; CSAT with Support KRs</div>
      </template>
    </div>

    <!-- Experiments Signal -->
    <div :class="['ok-signal-card', signals?.experiments.available ? 'ok-signal-card--live' : 'ok-signal-card--off']">
      <div class="ok-signal-card__head">
        <span class="ok-signal-card__label">
          <FlaskConical :size="14" class="ok-signal-icon ok-signal-icon--accent" aria-hidden="true" />
          Experiments
        </span>
        <span :class="['ok-badge', signals?.experiments.available ? 'ok-badge--accent' : '']">
          {{ signals?.experiments.available ? 'Live' : 'Absent' }}
        </span>
      </div>
      <template v-if="signals?.experiments.available">
        <div class="ok-signal-card__value ok-tabular">
          {{ signals.experiments.significantResults }}
          <span class="ok-signal-card__unit">sig wins</span>
        </div>
        <div class="ok-signal-card__sub ok-tabular">
          <template v-if="signals.experiments.highlights.length">
            Top: {{ signals.experiments.highlights[0].bestLiftPct }} ({{ signals.experiments.highlights[0].displayName }})
          </template>
          <template v-else>
            {{ signals.experiments.runningExperiments }} running · {{ signals.experiments.totalExperiments }} total
          </template>
        </div>
      </template>
      <template v-else>
        <div class="ok-signal-card__empty">Connect addon-experiments</div>
        <div class="ok-signal-card__sub">Pairs A/B lifts with Growth KRs</div>
      </template>
    </div>

    <!-- Code PRs Signal -->
    <div :class="['ok-signal-card', integrations?.code.available ? 'ok-signal-card--live' : 'ok-signal-card--off']">
      <div class="ok-signal-card__head">
        <span class="ok-signal-card__label">
          <GitPullRequest :size="14" class="ok-signal-icon ok-signal-icon--warning" aria-hidden="true" />
          Engineering Delivery
        </span>
        <span :class="['ok-badge', integrations?.code.available ? 'ok-badge--warning' : '']">
          {{ integrations?.code.available ? 'Live' : 'Absent' }}
        </span>
      </div>
      <template v-if="integrations?.code.available">
        <div class="ok-signal-card__value ok-tabular">
          {{ integrations.code.extra?.mergedPullRequests ?? 0 }}
          <span class="ok-signal-card__unit">merged PRs</span>
        </div>
        <div class="ok-signal-card__sub ok-tabular">
          {{ integrations.code.extra?.openPullRequests ?? 0 }} open · {{ integrations.code.count }} repos
        </div>
      </template>
      <template v-else>
        <div class="ok-signal-card__empty">Bind Code add-on</div>
        <div class="ok-signal-card__sub">Pairs PR velocity with Eng KRs</div>
      </template>
    </div>
  </section>
</template>
