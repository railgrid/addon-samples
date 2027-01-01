import { beforeEach, describe, expect, it } from 'vitest'
import type { IntegrationsResponse } from '../addon'
import {
  buildDiagnosticCommands,
  buildHistoryCSV,
  buildTargetCatalog,
  correlateStatuspageIncidents,
  escapeCSVCell,
  matchCodePullRequests,
  probeStatuspageDirectory,
  resetStatuspageCache,
} from './railgridIntegrations'

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

describe('railgridIntegrations', () => {
  beforeEach(() => {
    resetStatuspageCache()
  })

  it('probes companion addon-statuspage and correlates active incidents', async () => {
    const fetch = async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('/statusincidents')) {
        return json({
          items: [
            {
              metadata: { name: 'inc-payments-lag' },
              spec: {
                title: 'Elevated write latency on payments-db',
                impact: 'critical',
                status: 'investigating',
                affectedComponents: ['comp-payments-db'],
                startedAt: '2026-12-29T10:00:00Z',
              },
              status: { updateCount: 3, durationMinutes: 14 },
            },
            {
              metadata: { name: 'inc-resolved' },
              spec: {
                title: 'Old payments-db blip',
                impact: 'minor',
                status: 'resolved',
                affectedComponents: ['comp-payments-db'],
              },
            },
          ],
        })
      }
      return json({
        items: [
          {
            metadata: { name: 'comp-payments-db' },
            spec: { displayName: 'Payments DB Primary', group: 'Data Plane', status: 'major_outage' },
            status: { activeIncidents: 1 },
          },
        ],
      })
    }

    const dir = await probeStatuspageDirectory({ fetch, cluster: 'team1' })
    expect(dir.available).toBe(true)
    expect(dir.incidents).toHaveLength(2)

    const matched = correlateStatuspageIncidents(dir, { service: 'payments-db', targetName: 'payments-pg-prod' })
    expect(matched).toHaveLength(1)
    expect(matched[0].name).toBe('inc-payments-lag')
    expect(matched[0].impact).toBe('critical')
  })

  it('degrades Statuspage probe gracefully on 404/403', async () => {
    const fetch404 = async () => json({ message: 'not found' }, 404)
    const dir = await probeStatuspageDirectory({ fetch: fetch404, cluster: 'team-absent' })
    expect(dir.available).toBe(false)
    expect(dir.incidents).toEqual([])
  })

  it('ranks Edge and Infrastructure targets and generates tailored diagnostic commands', () => {
    const integrations: IntegrationsResponse = {
      edges: {
        available: true,
        totalCount: 2,
        connectedCount: 2,
        kubernetesCount: 1,
        linuxCount: 1,
        macosCount: 0,
        windowsCount: 0,
        targets: [
          { name: 'prod-us-east-1', kind: 'kubernetescluster', phase: 'Ready', connected: true, hostname: 'k8s-east' },
          { name: 'payments-pg-west', kind: 'linuxserver', phase: 'Ready', connected: true, hostname: 'pg-west.internal' },
        ],
      },
      infrastructure: {
        available: true,
        instanceCount: 1,
        templateCount: 1,
        readyCount: 1,
        instances: [{ name: 'payments-db-primary', template: 'postgresql-ha', phase: 'Ready', ready: true, url: 'https://pg.internal' }],
        templates: [],
      },
      code: {
        available: true,
        repositoryCount: 1,
        pullRequestCount: 1,
        repositories: [{ name: 'payments-infra', owner: 'acme', repoName: 'payments-infra' }],
        pullRequests: [{ name: 'pr-99', title: 'Fix payments-db failover script', branch: 'fix/failover', repositoryRef: 'payments-infra', number: 99, phase: 'Open' }],
      },
      worksuite: { available: false, libraryCount: 0, documentCount: 0, libraries: [], documents: [] },
      factory: { available: false, pipelineCount: 0, workItemCount: 0, pipelines: [], workItems: [] },
      agents: { available: false, agentCount: 0, runCount: 0, agents: [] },
    }

    const targets = buildTargetCatalog(integrations, {
      targetKind: 'linuxserver',
      targetName: 'payments-pg-west',
      service: 'payments-db',
      category: 'database',
    })
    expect(targets[0].name).toBe('payments-pg-west')
    expect(targets[0].kind).toBe('linuxserver')

    const cmds = buildDiagnosticCommands(targets[0], 'payments-db')
    expect(cmds.length).toBeGreaterThanOrEqual(2)
    expect(cmds[0].command).toContain('payments-pg-west')

    const prs = matchCodePullRequests(integrations, { service: 'payments-db', runbookName: 'postgres-failover' })
    expect(prs).toHaveLength(1)
    expect(prs[0].number).toBe(99)
  })

  it('escapes formula injection characters and RFC 4180 delimiters cleanly in CSV', () => {
    expect(escapeCSVCell('=CMD()')).toBe("'=CMD()")
    expect(escapeCSVCell('+1+1')).toBe("'+1+1")
    expect(escapeCSVCell('-2+3')).toBe("'-2+3")
    expect(escapeCSVCell('@SUM(A1)')).toBe("'@SUM(A1)")
    expect(escapeCSVCell('\tcmd')).toBe("'\tcmd")
    expect(escapeCSVCell('\rcmd')).toBe('"\'\rcmd"')
    expect(escapeCSVCell('\n=1+1')).toBe('"\'\n=1+1"')
    expect(escapeCSVCell(' \tfoo')).toBe("' \tfoo")
    expect(escapeCSVCell(' \nbar')).toBe('"\' \nbar"')
    expect(escapeCSVCell('   =HYPERLINK("x")')).toBe('"\'   =HYPERLINK(""x"")"')
    expect(escapeCSVCell('plain, "quoted"')).toBe('"plain, ""quoted"""')

    const csv = buildHistoryCSV([
      {
        name: 'exec-1',
        runbookRef: 'rb-1',
        runbookTitle: 'RB',
        title: '=evil()',
        service: 'payments',
        severity: 'sev1',
        category: 'database',
        environment: 'prod',
        state: 'completed',
        triggeredBy: 'alice',
        startedAt: '2026-12-29T10:00:00Z',
        totalSteps: 3,
        completedSteps: 3,
        skippedSteps: 0,
        failedSteps: 0,
        pendingSteps: 0,
        progressBps: 10000,
        durationSeconds: 120,
        estimatedMinutes: 10,
        slaVarianceSeconds: -480,
        slaVarianceBps: -8000,
      },
    ])
    expect(csv).toContain("'=evil()")
    expect(csv.endsWith('\r\n')).toBe(true)
  })
})
