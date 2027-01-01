import { newRunbookObject, type Runbook } from './addon'
import type { RunbooksAPI } from './api'

const DEMO_RUNBOOKS: Runbook[] = [
  newRunbookObject({
    name: 'postgres-primary-failover',
    title: 'PostgreSQL Primary Failover',
    service: 'payments-db',
    owner: 'data-platform',
    severity: 'sev1',
    category: 'database',
    description: 'Promote the synchronous standby replica in us-west-2 when the primary cluster becomes unresponsive or fails health checks.',
    estimatedMinutes: 25,
    tags: ['postgres', 'failover', 'tier-0'],
    active: true,
    steps: [
      {
        id: 'verify-primary-down',
        title: 'Confirm primary outage and replication lag',
        description: 'Check Patroni cluster status and verify zero WAL lag on the synchronous standby before promoting.',
        command: 'patronictl -c /etc/patroni/postgres.yml list payments-prod',
        ownerRole: 'IC',
        expectedMinutes: 3,
        requiresApproval: false,
        rollbackNote: 'Read-only verification; no rollback required.',
      },
      {
        id: 'approve-promotion',
        title: 'Authorize synchronous standby promotion',
        description: 'Obtain explicit sign-off from the DBA on-call or SRE Lead to avoid split-brain writes.',
        ownerRole: 'DBA Lead',
        expectedMinutes: 4,
        requiresApproval: true,
        rollbackNote: 'Abort before running failover if primary recovers.',
      },
      {
        id: 'execute-switchover',
        title: 'Promote standby replica to primary',
        description: 'Run controlled Patroni failover targeting payments-pg-west-2.',
        command: 'patronictl -c /etc/patroni/postgres.yml failover payments-prod --candidate payments-pg-west-2 --force',
        ownerRole: 'DBA',
        expectedMinutes: 8,
        requiresApproval: false,
        rollbackNote: 'Re-register old primary as replica using patronictl reinit payments-prod payments-pg-east-1.',
      },
      {
        id: 'update-pgbouncer-dns',
        title: 'Reload PgBouncer upstream DNS pool',
        description: 'Flush stale TCP connections and confirm checkout services bind to the new primary.',
        command: 'kubectl rollout restart deployment/pgbouncer -n payments',
        ownerRole: 'SRE',
        expectedMinutes: 5,
        requiresApproval: false,
        rollbackNote: 'Restore previous endpoint selector in pgbouncer ConfigMap.',
      },
      {
        id: 'verify-write-slo',
        title: 'Verify checkout write latency and error rate',
        description: 'Confirm p99 DB write latency < 45ms and HTTP 5xx rate < 0.1% for 5 consecutive minutes.',
        command: 'promtool query instant http://prometheus:9090 \'rate(pg_stat_database_xact_commit[5m])\'',
        ownerRole: 'IC',
        expectedMinutes: 5,
        requiresApproval: false,
        rollbackNote: 'Escalate to storage team if WAL archiving remains degraded.',
      },
    ],
  }),
  newRunbookObject({
    name: 'ingress-traffic-shift',
    title: 'Regional Ingress Traffic Shift',
    service: 'edge-gateway',
    owner: 'platform-sre',
    severity: 'sev1',
    category: 'incident',
    description: 'Drain customer traffic from an impaired edge region to healthy secondary POPs during high packet loss or TLS incidents.',
    estimatedMinutes: 18,
    tags: ['edge', 'dns', 'traffic'],
    active: true,
    steps: [
      {
        id: 'check-pop-health',
        title: 'Inspect regional POP saturation and BGP status',
        description: 'Confirm target secondary region has at least 40% spare ingress CPU headroom.',
        command: 'edgectl status --region us-east-1,us-west-2 --show-headroom',
        ownerRole: 'SRE',
        expectedMinutes: 3,
        requiresApproval: false,
        rollbackNote: 'Read-only health check.',
      },
      {
        id: 'approve-drain',
        title: 'Approve regional traffic drain',
        description: 'Confirm status page banner is posted before shifting 100% of production traffic.',
        ownerRole: 'IC',
        expectedMinutes: 3,
        requiresApproval: true,
        rollbackNote: 'Keep traffic split at 50/50 if latency rises in target region.',
      },
      {
        id: 'shift-weights',
        title: 'Shift DNS weights to healthy region',
        description: 'Ramp us-west-2 weight to 100% and us-east-1 to 0% with 30s TTL.',
        command: 'trafficctl weight set --service edge-gateway --us-east 0 --us-west 100',
        ownerRole: 'SRE',
        expectedMinutes: 7,
        requiresApproval: false,
        rollbackNote: 'trafficctl weight set --service edge-gateway --us-east 50 --us-west 50',
      },
      {
        id: 'confirm-slo-recovery',
        title: 'Confirm global availability SLO recovery',
        description: 'Verify synthetic probes across EU and US return 200 OK within 200ms.',
        ownerRole: 'IC',
        expectedMinutes: 5,
        requiresApproval: false,
      },
    ],
  }),
  newRunbookObject({
    name: 'canary-rollback-procedure',
    title: 'Production Canary Rollback',
    service: 'checkout-api',
    owner: 'commerce-eng',
    severity: 'sev2',
    category: 'deployment',
    description: 'Safely halt a progressive delivery canary and restore the previous stable container image digest.',
    estimatedMinutes: 12,
    tags: ['release', 'rollback', 'canary'],
    active: true,
    steps: [
      {
        id: 'pause-rollout',
        title: 'Pause progressive canary rollout',
        description: 'Freeze automated weight promotion while inspecting error spikes.',
        command: 'kubectl argo rollouts pause checkout-api -n commerce',
        ownerRole: 'Release Eng',
        expectedMinutes: 2,
        requiresApproval: false,
        rollbackNote: 'kubectl argo rollouts resume checkout-api -n commerce',
      },
      {
        id: 'abort-to-stable',
        title: 'Revert canary traffic to previous stable revision',
        description: 'Abort the active rollout so 100% of requests return to the last healthy ReplicaSet.',
        command: 'kubectl argo rollouts abort checkout-api -n commerce',
        ownerRole: 'SRE',
        expectedMinutes: 5,
        requiresApproval: false,
        rollbackNote: 'Re-trigger release pipeline from the patched tag.',
      },
      {
        id: 'verify-pods-ready',
        title: 'Verify pod readiness and checkout success rate',
        description: 'Ensure all pods are Ready and order creation errors fall below baseline.',
        command: 'kubectl rollout status deployment/checkout-api -n commerce --timeout=120s',
        ownerRole: 'Release Eng',
        expectedMinutes: 5,
        requiresApproval: false,
      },
    ],
  }),
  newRunbookObject({
    name: 'signing-key-rotation',
    title: 'JWT Signing Key Rotation',
    service: 'identity-service',
    owner: 'security-eng',
    severity: 'routine',
    category: 'security',
    description: 'Rotate active RS256 JWKS signing keys with dual-key overlap so existing user sessions stay valid.',
    estimatedMinutes: 30,
    tags: ['jwks', 'security', 'rotation'],
    active: false,
    steps: [
      {
        id: 'publish-next-key',
        title: 'Publish next public key in JWKS bundle',
        description: 'Append the new kid entry so downstream verifiers cache it prior to activation.',
        command: 'idctl jwks publish --kid key-2027-q1 --overlap-hours 24',
        ownerRole: 'Security',
        expectedMinutes: 8,
        requiresApproval: false,
        rollbackNote: 'Remove key-2027-q1 from JWKS bundle before promoting signer.',
      },
      {
        id: 'approve-cutover',
        title: 'Approve active token signer cutover',
        description: 'Verify downstream gateways have refreshed the new JWKS cache.',
        ownerRole: 'Security Lead',
        expectedMinutes: 7,
        requiresApproval: true,
        rollbackNote: 'Keep previous key active in signer config.',
      },
      {
        id: 'promote-signer',
        title: 'Switch identity signer to new private key',
        description: 'Flip the active signing kid and validate fresh tokens decode cleanly.',
        command: 'idctl signer activate --kid key-2027-q1',
        ownerRole: 'Security',
        expectedMinutes: 10,
        requiresApproval: false,
        rollbackNote: 'idctl signer activate --kid key-2026-q4',
      },
      {
        id: 'retire-old-key',
        title: 'Schedule deprecated key retirement',
        description: 'Mark old key for removal after max token TTL elapses.',
        ownerRole: 'Security',
        expectedMinutes: 5,
        requiresApproval: false,
      },
    ],
  }),
]

export async function seedDemoData(api: RunbooksAPI): Promise<{ runbooksCreated: number; executionsCreated: number }> {
  const existing = await api.listRunbooks()
  const existingNames = new Set(existing.map(r => r.metadata.name))
  let runbooksCreated = 0

  for (const rb of DEMO_RUNBOOKS) {
    if (!existingNames.has(rb.metadata.name)) {
      await api.createRunbook(rb)
      runbooksCreated++
    }
  }

  let executionsCreated = 0

  // 1. Completed canary rollback execution
  const ex1 = await api.startExecution('canary-rollback-procedure', {
    title: 'Checkout v4.18.2 spike rollback',
    incidentRef: 'INC-2026-089',
    environment: 'prod',
    triggeredBy: 'maya.chen',
  })
  executionsCreated++
  await api.updateStep(ex1.execution.metadata.name, { stepId: 'pause-rollout', status: 'completed', operator: 'maya.chen', outputNote: 'Paused at 15% canary weight after 502 spike.' })
  await api.updateStep(ex1.execution.metadata.name, { stepId: 'abort-to-stable', status: 'completed', operator: 'maya.chen', outputNote: 'Traffic restored to v4.18.1 stable ReplicaSet.' })
  await api.updateStep(ex1.execution.metadata.name, { stepId: 'verify-pods-ready', status: 'completed', operator: 'maya.chen', outputNote: 'All 18 pods Ready; error rate returned to 0.04%.' })
  await api.completeExecution(ex1.execution.metadata.name, {
    state: 'completed',
    summary: 'Canary aborted cleanly with zero customer order loss.',
  })

  // 2. Failed regional shift drill (shows realistic failure metrics & step bottleneck)
  const ex2 = await api.startExecution('ingress-traffic-shift', {
    title: 'Staging edge failover game day',
    incidentRef: 'DRILL-2026-14',
    environment: 'staging',
    triggeredBy: 'devon.brooks',
  })
  executionsCreated++
  await api.updateStep(ex2.execution.metadata.name, { stepId: 'check-pop-health', status: 'completed', operator: 'devon.brooks', outputNote: 'us-west-2 headroom at 52%.' })
  await api.updateStep(ex2.execution.metadata.name, { stepId: 'approve-drain', status: 'completed', operator: 'sre-lead', outputNote: 'Game day window confirmed.' })
  await api.updateStep(ex2.execution.metadata.name, { stepId: 'shift-weights', status: 'failed', operator: 'devon.brooks', outputNote: 'Rate limit exceeded on DNS API during weight update.' })
  await api.completeExecution(ex2.execution.metadata.name, {
    state: 'failed',
    summary: 'DNS API rate limit interrupted automated weight change; follow-up ticket opened.',
  })

  // 3. Active running Postgres failover execution (ready for interactive console demo)
  const ex3 = await api.startExecution('postgres-primary-failover', {
    title: 'Payments DB primary health degradation',
    incidentRef: 'INC-2026-104',
    environment: 'prod',
    triggeredBy: 'priya.nair',
  })
  executionsCreated++
  await api.updateStep(ex3.execution.metadata.name, { stepId: 'verify-primary-down', status: 'completed', operator: 'priya.nair', outputNote: 'Primary IO stall confirmed; standby lag is 0 bytes.' })
  await api.updateStep(ex3.execution.metadata.name, { stepId: 'approve-promotion', status: 'in_progress', operator: 'dba-oncall', outputNote: 'Reviewing active transaction snapshot before signing off.' })

  return { runbooksCreated, executionsCreated }
}
