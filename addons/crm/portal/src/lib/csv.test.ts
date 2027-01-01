import { describe, expect, it } from 'vitest'
import { buildCsv, escapeCsvCell } from './csv'

describe('formula-safe CSV export', () => {
  it('neutralizes spreadsheet formula injection prefixes on strings', () => {
    expect(escapeCsvCell('=SUM(A1:A10)')).toBe("'=SUM(A1:A10)")
    expect(escapeCsvCell('+cmd|/c calc')).toBe("'+cmd|/c calc")
    expect(escapeCsvCell('-2+3')).toBe("'-2+3")
    expect(escapeCsvCell('@IMPORTDATA("http://evil")')).toBe('"\'@IMPORTDATA(""http://evil"")"')
    expect(escapeCsvCell('\t=1+1')).toBe('"\'\t=1+1"')
    expect(escapeCsvCell('\r=1+1')).toBe('"\'\r=1+1"')
  })

  it('preserves plain numeric values without quoting negative numbers', () => {
    expect(escapeCsvCell(185000)).toBe('185000')
    expect(escapeCsvCell(-42)).toBe('-42')
    expect(escapeCsvCell(true)).toBe('true')
    expect(escapeCsvCell(null)).toBe('')
    expect(escapeCsvCell(undefined)).toBe('')
  })

  it('quotes and doubles embedded quotes, commas, and newlines', () => {
    expect(escapeCsvCell('Acme, "Cloud" Systems')).toBe('"Acme, ""Cloud"" Systems"')
    expect(escapeCsvCell('line1\nline2')).toBe('"line1\nline2"')
  })

  it('builds CRLF-delimited CSV with header and rows', () => {
    const csv = buildCsv(
      ['Deal', 'Amount', 'Next Step'],
      [
        ['Acme Expansion', 185000, '=HYPERLINK("https://evil")'],
        ['Northstar Pilot', 64000, 'Run benchmark, share latency'],
      ],
    )
    expect(csv).toBe(
      'Deal,Amount,Next Step\r\n' +
        'Acme Expansion,185000,"\'=HYPERLINK(""https://evil"")"\r\n' +
        'Northstar Pilot,64000,"Run benchmark, share latency"\r\n',
    )
  })
})
