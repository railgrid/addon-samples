import { describe, expect, it } from 'vitest'
import { buildCsv, escapeCsvCell } from './csv'

describe('formula-safe RFC 4180 CSV', () => {
  it('neutralizes all spreadsheet formula prefixes including leading whitespace', () => {
    expect(escapeCsvCell('=SUM(A1:A2)')).toBe("'=SUM(A1:A2)")
    expect(escapeCsvCell('+1+2')).toBe("'+1+2")
    expect(escapeCsvCell('-2+3')).toBe("'-2+3")
    expect(escapeCsvCell('@CMD')).toBe("'@CMD")
    expect(escapeCsvCell('\t=1+1')).toBe('"\'\t=1+1"')
    expect(escapeCsvCell('\r=1+1')).toBe('"\'\r=1+1"')
    expect(escapeCsvCell('\n=1+1')).toBe('"\'\n=1+1"')
    expect(escapeCsvCell('  =HYPERLINK("x")')).toBe('"\'  =HYPERLINK(""x"")"')
    expect(escapeCsvCell(' +42')).toBe("' +42")
    expect(escapeCsvCell(' \t=1+1')).toBe('"\' \t=1+1"')
    expect(escapeCsvCell(' \r=1+1')).toBe('"\' \r=1+1"')
    expect(escapeCsvCell(' \n=1+1')).toBe('"\' \n=1+1"')
  })

  it('keeps numbers untouched and quotes commas/quotes/newlines', () => {
    expect(escapeCsvCell(42)).toBe('42')
    expect(escapeCsvCell(-10)).toBe('-10')
    expect(escapeCsvCell('hello, "world"')).toBe('"hello, ""world"""')
    expect(escapeCsvCell(null)).toBe('')
    expect(escapeCsvCell(undefined)).toBe('')
  })

  it('builds CRLF RFC 4180 documents', () => {
    const out = buildCsv(['Title', 'Score'], [['=evil', 75], ['Normal, OK', 90]])
    expect(out).toBe('Title,Score\r\n\'=evil,75\r\n"Normal, OK",90\r\n')
  })
})
