// Formula-safe RFC 4180 CSV serializer and browser download helper.
// Neutralizes spreadsheet formula injection by prefixing cells beginning with
// =, +, -, @, \t, \r, \n, or leading whitespace followed by a formula trigger.

const FORMULA_START = /^[=+\-@\t\r\n]/
const WHITESPACE_FORMULA_START = /^\s+[=+\-@\t\r\n]/

export type CsvCell = string | number | boolean | null | undefined

export function escapeCsvCell(value: CsvCell): string {
  if (value === null || value === undefined) return ''
  let text = String(value)
  if (typeof value === 'string' && (FORMULA_START.test(text) || WHITESPACE_FORMULA_START.test(text))) {
    text = `'${text}`
  }
  if (/[",\t\r\n]/.test(text)) {
    return `"${text.replace(/"/g, '""')}"`
  }
  return text
}

export function buildCsv(headers: readonly string[], rows: readonly (readonly CsvCell[])[]): string {
  const lines = [headers.map(escapeCsvCell).join(',')]
  for (const row of rows) {
    lines.push(row.map(escapeCsvCell).join(','))
  }
  return lines.join('\r\n') + '\r\n'
}

export function downloadCsv(filename: string, headers: readonly string[], rows: readonly (readonly CsvCell[])[]): void {
  const csv = buildCsv(headers, rows)
  const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename.endsWith('.csv') ? filename : `${filename}.csv`
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
