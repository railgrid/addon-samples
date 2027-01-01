import { describe, expect, it } from 'vitest'
import {
  elementTag,
  formatAgeHours,
  formatBpsPercent,
  formatMoodScore,
  formatSchedule,
  parseMembersText,
  pluralize,
  slugify,
  teamStatus,
  type StandupTeam,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses data-railgrid-element or falls back to railgrid-addon-standups', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-standups-custom' }))).toBe('railgrid-addon-standups-custom')
    expect(elementTag(null)).toBe('railgrid-addon-standups')
  })
})

describe('formatting helpers', () => {
  it('pluralizes cleanly without (s)', () => {
    expect(pluralize(1, 'member')).toBe('1 member')
    expect(pluralize(3, 'member')).toBe('3 members')
    expect(pluralize(0, 'entry', 'entries')).toBe('0 entries')
  })

  it('formats basis points and mood scores with exact integer math', () => {
    expect(formatBpsPercent(8571)).toBe('85.7%')
    expect(formatBpsPercent(0)).toBe('0.0%')
    expect(formatMoodScore(420)).toBe('4.20')
    expect(formatMoodScore(0)).toBe('—')
  })

  it('formats schedules and ages', () => {
    expect(formatSchedule([1, 2, 3, 4, 5])).toBe('Mon–Fri')
    expect(formatSchedule([1, 3, 5])).toBe('Mon, Wed, Fri')
    expect(formatAgeHours(0)).toBe('< 1h')
    expect(formatAgeHours(6)).toBe('6h')
    expect(formatAgeHours(27)).toBe('1d 3h')
  })

  it('parses members and slugifies display names', () => {
    expect(slugify('Core Platform & Infra!')).toBe('core-platform-infra')
    expect(parseMembersText('Maya Chen, maya@acme.dev, Staff Eng\nLiam Patel <liam@acme.dev> (Backend)')).toEqual([
      { name: 'Maya Chen', email: 'maya@acme.dev', role: 'Staff Eng' },
      { name: 'Liam Patel', email: 'liam@acme.dev', role: 'Backend' },
    ])
  })

  it('computes team status', () => {
    const t = (active?: boolean, del?: string): StandupTeam => ({
      metadata: { name: 'core', ...(del ? { deletionTimestamp: del } : {}) },
      spec: { active },
    })
    expect(teamStatus(t(true))).toBe('Active')
    expect(teamStatus(t(false))).toBe('Paused')
    expect(teamStatus(t(true, '2026-12-29T00:00:00Z'))).toBe('Deleting')
  })
})
