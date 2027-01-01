import { describe, expect, it } from 'vitest'
import { buildLeaderboardCSV, escapeCSVCell } from './export'

describe('escapeCSVCell', () => {
  it('neutralizes formula injection prefixes including after whitespace', () => {
    expect(escapeCSVCell('=SUM(A1:A2)')).toBe("'=SUM(A1:A2)")
    expect(escapeCSVCell('+cmd|"/c calc"')).toBe('"\'+cmd|""/c calc"""')
    expect(escapeCSVCell('-10%')).toBe("'-10%")
    expect(escapeCSVCell('@evil')).toBe("'@evil")
    expect(escapeCSVCell('  =1+1')).toBe("'  =1+1")
    expect(escapeCSVCell('\tcmd')).toBe("'\tcmd")
    expect(escapeCSVCell('\rcmd')).toBe('"\'\rcmd"')
    expect(escapeCSVCell('\ncmd')).toBe('"\'\ncmd"')
  })

  it('keeps pure finite numbers unquoted', () => {
    expect(escapeCSVCell(42)).toBe('42')
    expect(escapeCSVCell(-12.5)).toBe('-12.5')
    expect(escapeCSVCell(Number.NaN)).toBe('')
  })

  it('escapes commas and quotes per RFC 4180', () => {
    expect(escapeCSVCell('Acme, "Enterprise"')).toBe('"Acme, ""Enterprise"""')
  })
})

describe('buildLeaderboardCSV', () => {
  it('builds formula-safe CRLF CSV with enrichment columns', () => {
    const csv = buildLeaderboardCSV(
      [
        {
          name: 'saml-sso',
          uid: 'u1',
          boardRef: 'core',
          title: '=HYPERLINK("https://evil.example")',
          status: 'planned',
          category: 'security',
          voteCount: 4,
          commentCount: 2,
          impactARRCents: 5000000,
          priorityScore: '75.4',
          priorityValue: 75.4,
          tags: ['sso', 'enterprise'],
        },
      ],
      { 'saml-sso': { enterpriseCount: 2, linkedExperiments: 1, liveArrCents: 12000000, liveScore: '94.8' } },
    )
    expect(csv).toContain('"\'=HYPERLINK(""https://evil.example"")"')
    expect(csv).toContain(',120000,94.8,2,1,')
    expect(csv.endsWith('\r\n')).toBe(true)
  })
})
