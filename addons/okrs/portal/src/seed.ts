import { GROUP, VERSION, type Cycle, type KeyResult, type Objective } from './addon'
import type { OKRsAPI } from './api'

async function ensureExists<T>(fn: () => Promise<T>): Promise<void> {
  try {
    await fn()
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err)
    if (!msg.toLowerCase().includes('already exists')) throw err
  }
}

export async function seedDemoWorkspace(api: OKRsAPI): Promise<void> {
  const cycleName = 'q1-2027'
  const cycle: Cycle = {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'Cycle',
    metadata: { name: cycleName },
    spec: {
      displayName: 'Q1 2027',
      startsAt: '2026-11-15',
      endsAt: '2027-02-15',
      state: 'active',
      description: 'Scale enterprise adoption, tighten platform latency, and hit net revenue retention targets.',
    },
  }
  await ensureExists(() => api.createCycle(cycle))

  const objectives: Objective[] = [
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'Objective',
      metadata: { name: 'obj-enterprise-growth' },
      spec: {
        title: 'Accelerate enterprise platform adoption',
        description: 'Become the default internal developer platform for Fortune 1000 engineering orgs.',
        cycleRef: cycleName,
        owner: 'maya.chen@acme.io',
        team: 'Company',
        level: 'company',
        state: 'on_track',
      },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'Objective',
      metadata: { name: 'obj-platform-reliability' },
      spec: {
        title: 'Deliver sub-100ms API reliability at scale',
        description: 'Eliminate tail-latency spikes and improve multi-region fault tolerance.',
        cycleRef: cycleName,
        parentObjectiveRef: 'obj-enterprise-growth',
        owner: 'david.kim@acme.io',
        team: 'Engineering',
        level: 'department',
        state: 'on_track',
      },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'Objective',
      metadata: { name: 'obj-product-activation' },
      spec: {
        title: 'Cut new workspace time-to-first-value in half',
        description: 'Streamline onboarding templates and interactive setup guides.',
        cycleRef: cycleName,
        parentObjectiveRef: 'obj-enterprise-growth',
        owner: 'sarah.patel@acme.io',
        team: 'Product',
        level: 'department',
        state: 'at_risk',
      },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'Objective',
      metadata: { name: 'obj-sales-expansion' },
      spec: {
        title: 'Expand mid-market accounts into annual contracts',
        description: 'Convert high-usage workspaces into committed enterprise plans.',
        cycleRef: cycleName,
        parentObjectiveRef: 'obj-enterprise-growth',
        owner: 'alex.rivera@acme.io',
        team: 'Sales',
        level: 'team',
        state: 'on_track',
      },
    },
  ]

  for (const obj of objectives) {
    await ensureExists(() => api.createObjective(obj))
  }

  const keyResults: KeyResult[] = [
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'KeyResult',
      metadata: { name: 'kr-net-new-arr' },
      spec: {
        title: 'Add $2.5M in net-new enterprise ARR',
        objectiveRef: 'obj-enterprise-growth',
        cycleRef: cycleName,
        owner: 'maya.chen@acme.io',
        metricType: 'currency_cents',
        startValue: 0,
        targetValue: 250000000,
        currentValue: 135000000,
        weight: 2,
        confidence: 'high',
      },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'KeyResult',
      metadata: { name: 'kr-nrr-pct' },
      spec: {
        title: 'Maintain net revenue retention above 128%',
        objectiveRef: 'obj-enterprise-growth',
        cycleRef: cycleName,
        owner: 'maya.chen@acme.io',
        metricType: 'percent',
        startValue: 118,
        targetValue: 128,
        currentValue: 123,
        weight: 1,
        confidence: 'medium',
      },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'KeyResult',
      metadata: { name: 'kr-api-p99-latency' },
      spec: {
        title: 'Reduce gateway p99 latency from 450ms to 95ms',
        objectiveRef: 'obj-platform-reliability',
        cycleRef: cycleName,
        owner: 'david.kim@acme.io',
        metricType: 'number',
        startValue: 450,
        targetValue: 95,
        currentValue: 210,
        weight: 2,
        confidence: 'high',
        notes: 'Decreasing target measured at edge ingress in milliseconds.',
      },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'KeyResult',
      metadata: { name: 'kr-multi-region-failover' },
      spec: {
        title: 'Complete automated multi-region failover game day',
        objectiveRef: 'obj-platform-reliability',
        cycleRef: cycleName,
        owner: 'david.kim@acme.io',
        metricType: 'boolean',
        startValue: 0,
        targetValue: 1,
        currentValue: 1,
        weight: 1,
        confidence: 'high',
      },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'KeyResult',
      metadata: { name: 'kr-day7-activation' },
      spec: {
        title: 'Raise Day-7 workspace activation from 38% to 65%',
        objectiveRef: 'obj-product-activation',
        cycleRef: cycleName,
        owner: 'sarah.patel@acme.io',
        metricType: 'percent',
        startValue: 38,
        targetValue: 65,
        currentValue: 44,
        weight: 2,
        confidence: 'low',
      },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'KeyResult',
      metadata: { name: 'kr-onboarding-templates' },
      spec: {
        title: 'Ship 12 verified one-click starter templates',
        objectiveRef: 'obj-product-activation',
        cycleRef: cycleName,
        owner: 'sarah.patel@acme.io',
        metricType: 'number',
        startValue: 0,
        targetValue: 12,
        currentValue: 5,
        weight: 1,
        confidence: 'medium',
      },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'KeyResult',
      metadata: { name: 'kr-annual-upgrades' },
      spec: {
        title: 'Convert 40 monthly workspaces to annual plans',
        objectiveRef: 'obj-sales-expansion',
        cycleRef: cycleName,
        owner: 'alex.rivera@acme.io',
        metricType: 'number',
        startValue: 0,
        targetValue: 40,
        currentValue: 26,
        weight: 2,
        confidence: 'high',
      },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'KeyResult',
      metadata: { name: 'kr-expansion-pipeline' },
      spec: {
        title: 'Build $1.2M qualified expansion pipeline',
        objectiveRef: 'obj-sales-expansion',
        cycleRef: cycleName,
        owner: 'alex.rivera@acme.io',
        metricType: 'currency_cents',
        startValue: 0,
        targetValue: 120000000,
        currentValue: 82000000,
        weight: 1,
        confidence: 'high',
      },
    },
  ]

  for (const kr of keyResults) {
    await ensureExists(() => api.createKeyResult(kr))
  }

  // Record realistic check-ins via the real verb endpoint.
  const checkins: Array<{ kr: string; value: number; confidence: 'high' | 'medium' | 'low'; note: string }> = [
    { kr: 'kr-net-new-arr', value: 148000000, confidence: 'high', note: 'Closed two 6-figure financial services renewals ahead of schedule.' },
    { kr: 'kr-api-p99-latency', value: 165, confidence: 'high', note: 'Rolled out connection pooling and edge cache warming across us-east/eu-west.' },
    { kr: 'kr-day7-activation', value: 45, confidence: 'low', note: 'Signup friction improved slightly; still blocked on SSO wizard copy.' },
    { kr: 'kr-annual-upgrades', value: 28, confidence: 'high', note: 'Two mid-market expansions signed annual multi-workspace agreements.' },
  ]
  for (const c of checkins) {
    await api.checkinKeyResult(c.kr, { value: c.value, confidence: c.confidence, note: c.note })
  }
}
