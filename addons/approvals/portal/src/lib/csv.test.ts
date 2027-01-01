import { describe, expect, it } from 'vitest'
import { buildAuditCsv, buildInboxCsv, escapeCsvCell, sanitizeCsvCell } from './csv'

describe('csv formula safety & RFC 4180 escaping', () => {
  it('neutralizes all formula triggers including whitespace-prefixed variants', () => {
    expect(sanitizeCsvCell('=SUM(A1:A2)')).toBe("'=SUM(A1:A2)")
    expect(sanitizeCsvCell('+cmd|/C calc')).toBe("'+cmd|/C calc")
    expect(sanitizeCsvCell('-1+2')).toBe("'-1+2")
    expect(sanitizeCsvCell('@RISK')).toBe("'@RISK")
    expect(sanitizeCsvCell('\t=1')).toBe("'\t=1")
    expect(sanitizeCsvCell('\r=1')).toBe("'\r=1")
    expect(sanitizeCsvCell('\n=1')).toBe("'\n=1")
    expect(sanitizeCsvCell('   =evil')).toBe("'   =evil")
    expect(sanitizeCsvCell('   \tpayload')).toBe("'   \tpayload")
    expect(sanitizeCsvCell('normal text')).toBe('normal text')
  })

  it('quotes cells containing commas, quotes, or newlines per RFC 4180', () => {
    expect(escapeCsvCell('Datadog, "Enterprise"')).toBe('"Datadog, ""Enterprise"""')
    expect(escapeCsvCell('line1\nline2')).toBe('"line1\nline2"')
    expect(escapeCsvCell('=HYPERLINK("http://x","y")')).toBe('"\'=HYPERLINK(""http://x"",""y"")"')
  })

  it('builds inbox and audit CSV documents with CRLF line endings', () => {
    const inbox = buildInboxCsv([
      {
        name: 'req-1',
        uid: 'u-1',
        title: '=Injected Title',
        category: 'purchase',
        policyRef: 'saas-procurement',
        requester: 'alice@acme.io',
        amountCents: 120000,
        currency: 'USD',
        priority: 'high',
        state: 'pending',
        currentStageIndex: 0,
        stageCount: 2,
        approvalsInStage: 1,
        requiredInStage: 2,
        decisionCount: 1,
        slaBreached: false,
        escalated: false,
      },
    ])
    expect(inbox).toContain('\r\n')
    expect(inbox).toContain("'=Injected Title")
    expect(inbox).toContain('$1,200.00')

    const audit = buildAuditCsv([
      {
        id: 'd-1',
        requestUid: 'u-1',
        requestName: 'req-1',
        stageKey: 'sec',
        stageLabel: 'Security',
        actor: 'sec@acme.io',
        decision: 'approved',
        comment: '+Approved, verified',
        createdAt: '2026-12-29T10:00:00Z',
      },
    ])
    expect(audit).toContain('"\'+Approved, verified"')
  })
})
