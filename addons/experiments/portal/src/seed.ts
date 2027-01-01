import { GROUP, VERSION, type EventInput, type Experiment, type MetricDefinition } from './addon'
import type { ExperimentsAPI } from './api'

// Deterministic PRNG (Mulberry32) so demo seeding produces reproducible data.
function mulberry32(seed: number): () => number {
  let a = seed >>> 0
  return () => {
    a |= 0
    a = (a + 0x6d2b79f5) | 0
    let t = Math.imul(a ^ (a >>> 15), 1 | a)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

function isoDaysAgo(daysAgo: number, hourOffset: number): string {
  const d = new Date()
  d.setUTCHours(10 + (hourOffset % 10), hourOffset % 60, 0, 0)
  d.setUTCDate(d.getUTCDate() - daysAgo)
  return d.toISOString().replace(/\.\d{3}Z$/, 'Z')
}

const DEMO_SEGMENTS = ['web', 'mobile', 'enterprise']

function buildDemoEvents(
  prefix: string,
  seed: number,
  metricName: string,
  arms: Array<{ key: string; exposures: number; convRate: number; guardrailRate?: number }>,
  guardrailMetric?: string,
): EventInput[] {
  const rng = mulberry32(seed)
  const out: EventInput[] = []
  let seq = 0
  for (const arm of arms) {
    for (let i = 0; i < arm.exposures; i++) {
      const day = i % 7
      const segment = DEMO_SEGMENTS[i % DEMO_SEGMENTS.length]
      const subjectId = `${prefix}-${arm.key}-${i}`
      out.push({
        id: `${prefix}-e-${seq++}`,
        subjectId,
        variantKey: arm.key,
        eventType: 'exposure',
        metricName,
        segment,
        occurredAt: isoDaysAgo(day, i),
      })
      const segBonus = segment === 'enterprise' ? 0.025 : segment === 'web' ? 0.01 : -0.015
      if (rng() < Math.max(0.01, Math.min(0.95, arm.convRate + segBonus))) {
        out.push({
          id: `${prefix}-c-${seq++}`,
          subjectId,
          variantKey: arm.key,
          eventType: 'conversion',
          metricName,
          segment,
          value: 1,
          occurredAt: isoDaysAgo(day, i + 1),
        })
      }
      if (guardrailMetric && arm.guardrailRate && rng() < arm.guardrailRate) {
        out.push({
          id: `${prefix}-g-${seq++}`,
          subjectId,
          variantKey: arm.key,
          eventType: 'conversion',
          metricName: guardrailMetric,
          segment,
          value: 1,
          occurredAt: isoDaysAgo(day, i + 2),
        })
      }
    }
  }
  return out
}

async function sendBatches(api: ExperimentsAPI, experimentName: string, events: EventInput[]): Promise<void> {
  const chunkSize = 400
  for (let i = 0; i < events.length; i += chunkSize) {
    await api.recordEvents(experimentName, { events: events.slice(i, i + chunkSize) })
  }
}

async function ensureMetric(api: ExperimentsAPI, metric: MetricDefinition): Promise<void> {
  try {
    await api.createMetric(metric)
  } catch (err) {
    if (!(err instanceof Error && /already exists/i.test(err.message))) throw err
  }
}

async function ensureExperiment(api: ExperimentsAPI, exp: Experiment): Promise<void> {
  try {
    await api.createExperiment(exp)
  } catch (err) {
    if (!(err instanceof Error && /already exists/i.test(err.message))) throw err
  }
}

export async function seedDemoWorkspace(api: ExperimentsAPI): Promise<void> {
  const metrics: MetricDefinition[] = [
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'MetricDefinition',
      metadata: { name: 'checkout-conversion' },
      spec: {
        displayName: 'Checkout Conversion Rate',
        eventName: 'checkout_completed',
        description: 'Share of exposed sessions completing an order within 24 hours.',
        direction: 'higher_is_better',
        unit: 'percent',
        sourceType: 'native',
        minimumDetectableEffectPct: 8,
        tags: ['revenue', 'funnel'],
      },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'MetricDefinition',
      metadata: { name: 'trial-activation' },
      spec: {
        displayName: 'Workspace Trial Activation',
        eventName: 'workspace_activated',
        description: 'Percentage of new signups reaching their first completed workflow.',
        direction: 'higher_is_better',
        unit: 'percent',
        sourceType: 'semantic-ai',
        semanticModelRef: 'growth-core-model',
        semanticDataset: 'workspace_funnel',
        semanticMetric: 'trial_activation_rate',
        minimumDetectableEffectPct: 10,
        tags: ['growth', 'onboarding'],
      },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'MetricDefinition',
      metadata: { name: 'checkout-error-rate' },
      spec: {
        displayName: 'Checkout API Error Rate',
        eventName: 'checkout_error',
        description: 'Guardrail tracking 4xx/5xx checkout payment failures per exposed session.',
        direction: 'lower_is_better',
        unit: 'percent',
        sourceType: 'data-warehouse',
        warehouseTableRef: 'checkout_telemetry_events',
        minimumDetectableEffectPct: 15,
        tags: ['guardrail', 'reliability'],
      },
    },
  ]

  for (const m of metrics) await ensureMetric(api, m)

  const demoExperiments: Array<{ spec: Experiment; events: EventInput[] }> = [
    {
      spec: {
        apiVersion: `${GROUP}/${VERSION}`,
        kind: 'Experiment',
        metadata: { name: 'one-click-checkout' },
        spec: {
          displayName: 'One-Click Checkout Drawer',
          hypothesis: 'Replacing the 3-step checkout modal with an inline drawer lifts completion rate by at least 12% without raising payment error rates.',
          owner: 'growth-payments',
          primaryMetricRef: 'checkout-conversion',
          guardrailMetricRefs: ['checkout-error-rate'],
          repositoryRef: 'addon-experiments',
          featureFlagKey: 'ff_one_click_checkout_drawer',
          tags: ['checkout', 'revenue', 'q4'],
          state: 'running',
          hashSalt: 'chk-drawer-2026',
          trafficAllocationPct: 100,
          targetSampleSize: 2000,
          confidenceLevel: 0.95,
          startedAt: isoDaysAgo(7, 0),
          variants: [
            { key: 'control', name: '3-Step Modal', weight: 50, isControl: true },
            { key: 'drawer', name: 'Inline Drawer', weight: 50 },
          ],
        },
      },
      events: buildDemoEvents(
        'occ',
        101,
        'checkout-conversion',
        [
          { key: 'control', exposures: 620, convRate: 0.145, guardrailRate: 0.028 },
          { key: 'drawer', exposures: 615, convRate: 0.215, guardrailRate: 0.024 },
        ],
        'checkout-error-rate',
      ),
    },
    {
      spec: {
        apiVersion: `${GROUP}/${VERSION}`,
        kind: 'Experiment',
        metadata: { name: 'onboarding-checklist' },
        spec: {
          displayName: 'Guided Onboarding Checklist',
          hypothesis: 'Showing a 3-item setup checklist increases first-week workspace activation.',
          owner: 'growth-activation',
          primaryMetricRef: 'trial-activation',
          repositoryRef: 'railgrid',
          featureFlagKey: 'ff_guided_onboarding_checklist',
          tags: ['onboarding', 'activation'],
          state: 'concluded',
          hashSalt: 'onb-check-2026',
          trafficAllocationPct: 100,
          targetSampleSize: 1200,
          confidenceLevel: 0.95,
          startedAt: isoDaysAgo(14, 0),
          concludedAt: isoDaysAgo(2, 0),
          winningVariant: 'checklist',
          conclusionNotes: 'Shipped globally after hitting +28% relative lift at p<0.001.',
          variants: [
            { key: 'control', name: 'Blank Dashboard', weight: 50, isControl: true },
            { key: 'checklist', name: '3-Step Checklist', weight: 50 },
          ],
        },
      },
      events: buildDemoEvents('onb', 202, 'trial-activation', [
        { key: 'control', exposures: 540, convRate: 0.22 },
        { key: 'checklist', exposures: 535, convRate: 0.295 },
      ]),
    },
    {
      spec: {
        apiVersion: `${GROUP}/${VERSION}`,
        kind: 'Experiment',
        metadata: { name: 'pricing-annual-toggle' },
        spec: {
          displayName: 'Annual Savings Toggle Copy',
          hypothesis: 'Highlighting exact dollar savings outperforms generic "Save 20%" copy.',
          owner: 'monetization',
          primaryMetricRef: 'checkout-conversion',
          guardrailMetricRefs: ['checkout-error-rate'],
          repositoryRef: 'pencil-shop',
          featureFlagKey: 'ff_annual_savings_copy',
          tags: ['pricing', 'revenue'],
          state: 'running',
          hashSalt: 'price-copy-2026',
          trafficAllocationPct: 50,
          targetSampleSize: 1500,
          confidenceLevel: 0.95,
          startedAt: isoDaysAgo(5, 0),
          variants: [
            { key: 'control', name: 'Save 20%', weight: 50, isControl: true },
            { key: 'dollars', name: 'Save $240/yr', weight: 50 },
          ],
        },
      },
      events: buildDemoEvents(
        'prc',
        303,
        'checkout-conversion',
        [
          { key: 'control', exposures: 310, convRate: 0.11, guardrailRate: 0.025 },
          { key: 'dollars', exposures: 305, convRate: 0.118, guardrailRate: 0.026 },
        ],
        'checkout-error-rate',
      ),
    },
    {
      spec: {
        apiVersion: `${GROUP}/${VERSION}`,
        kind: 'Experiment',
        metadata: { name: 'search-reranker-v2' },
        spec: {
          displayName: 'Search Reranker v2 (SRM Demo)',
          hypothesis: 'Semantic reranking boosts activation for long-tail queries.',
          owner: 'search-platform',
          primaryMetricRef: 'trial-activation',
          repositoryRef: 'railgrid',
          featureFlagKey: 'ff_hybrid_reranker_v2',
          tags: ['search', 'ml'],
          state: 'paused',
          hashSalt: 'rerank-srm-2026',
          trafficAllocationPct: 100,
          targetSampleSize: 2000,
          confidenceLevel: 0.95,
          startedAt: isoDaysAgo(6, 0),
          variants: [
            { key: 'control', name: 'BM25 Baseline', weight: 50, isControl: true },
            { key: 'rerank', name: 'Hybrid Reranker', weight: 50 },
          ],
        },
      },
      // Deliberate 62/38 split to trigger real chi-squared SRM warning banner.
      events: buildDemoEvents('srm', 404, 'trial-activation', [
        { key: 'control', exposures: 370, convRate: 0.18 },
        { key: 'rerank', exposures: 230, convRate: 0.19 },
      ]),
    },
  ]

  for (const item of demoExperiments) {
    await ensureExperiment(api, item.spec)
    await sendBatches(api, item.spec.metadata.name, item.events)
  }
}
