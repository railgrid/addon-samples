import { describe, expect, it } from 'vitest'
import {
  computeConsensusLocal,
  elementTag,
  formatBpsPercent,
  formatSalaryBand,
  formatScore,
  formatShortDate,
  pluralize,
  sanitizeCSVCell,
  slugify,
} from './addon'

describe('addon helpers', () => {
  it('derives element tag from script attribute or falls back to recruiting', () => {
    expect(elementTag({ getAttribute: () => 'railgrid-addon-custom-123' })).toBe('railgrid-addon-custom-123')
    expect(elementTag(null)).toBe('railgrid-addon-recruiting')
  })

  it('formats scores, BPS percentages, salary bands, dates, pluralization, and slugs', () => {
    expect(formatScore(375)).toBe('3.75')
    expect(formatScore(0)).toBe('—')
    expect(formatBpsPercent(6250)).toBe('62.5%')
    expect(formatSalaryBand(21500000, 25500000)).toBe('$215k–$255k')
    expect(formatShortDate('2026-12-29')).toBe('Dec 29, 2026')
    expect(formatShortDate('2026-12-29T08:15:30.123Z')).toBe('Dec 29, 2026')
    expect(pluralize(1, 'candidate')).toBe('1 candidate')
    expect(pluralize(3, 'candidate')).toBe('3 candidates')
    expect(slugify('Staff Platform Engineer!')).toBe('staff-platform-engineer')
  })

  it('neutralizes CSV formula injection triggers including leading whitespace', () => {
    expect(sanitizeCSVCell('=SUM(A1)')).toBe("'=SUM(A1)")
    expect(sanitizeCSVCell('+cmd')).toBe("'+cmd")
    expect(sanitizeCSVCell('-1+2')).toBe("'-1+2")
    expect(sanitizeCSVCell('@evil')).toBe("'@evil")
    expect(sanitizeCSVCell('\t=1')).toBe("'\t=1")
    expect(sanitizeCSVCell('\r\n=1')).toBe("'\r\n=1")
    expect(sanitizeCSVCell('  +foo')).toBe("'  +foo")
    expect(sanitizeCSVCell('Safe Value')).toBe('Safe Value')
    expect(sanitizeCSVCell('')).toBe('')
  })

  it('computes hiring consensus verdicts accurately', () => {
    expect(computeConsensusLocal([]).verdict).toBe('pending')
    expect(computeConsensusLocal([
      { id: '1', candidateUid: 'u', candidateName: 'c', jobName: 'j', stage: 'onsite', interviewerName: 'A', interviewerEmail: 'a@b', recommendation: 'strong_yes', overallScore: 4, criteriaScores: {}, submittedAt: '' },
      { id: '2', candidateUid: 'u', candidateName: 'c', jobName: 'j', stage: 'onsite', interviewerName: 'B', interviewerEmail: 'b@b', recommendation: 'yes', overallScore: 4, criteriaScores: {}, submittedAt: '' },
    ]).label).toBe('Strong Hire')
    expect(computeConsensusLocal([
      { id: '1', candidateUid: 'u', candidateName: 'c', jobName: 'j', stage: 'onsite', interviewerName: 'A', interviewerEmail: 'a@b', recommendation: 'yes', overallScore: 3, criteriaScores: {}, submittedAt: '' },
    ]).label).toBe('Hire')
    expect(computeConsensusLocal([
      { id: '1', candidateUid: 'u', candidateName: 'c', jobName: 'j', stage: 'onsite', interviewerName: 'A', interviewerEmail: 'a@b', recommendation: 'no', overallScore: 2, criteriaScores: {}, submittedAt: '' },
    ]).label).toBe('No Hire')
  })
})
