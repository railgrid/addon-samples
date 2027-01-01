import { describe, expect, it } from 'vitest'
import {
  BUILD_NAME,
  GROUP,
  elementTag,
  formatBpsPercent,
  formatDuration,
  pluralize,
  slugify,
} from './addon'

describe('addon helpers', () => {
  it('exports runbooks identity and elementTag fallback', () => {
    expect(GROUP).toBe('runbooks.samples.railgrid.ai')
    expect(BUILD_NAME).toBe('runbooks')
    expect(elementTag(null)).toBe('railgrid-addon-runbooks')
    expect(elementTag({ getAttribute: () => 'custom-runbooks-el' })).toBe('custom-runbooks-el')
  })

  it('formats pluralized counts without (s)', () => {
    expect(pluralize(0, 'step')).toBe('0 steps')
    expect(pluralize(1, 'step')).toBe('1 step')
    expect(pluralize(5, 'step')).toBe('5 steps')
    expect(pluralize(1, 'execution')).toBe('1 execution')
    expect(pluralize(2, 'execution')).toBe('2 executions')
  })

  it('formats basis points and durations cleanly', () => {
    expect(formatBpsPercent(0)).toBe('0%')
    expect(formatBpsPercent(7500)).toBe('75%')
    expect(formatBpsPercent(9250)).toBe('92.5%')
    expect(formatBpsPercent(10000)).toBe('100%')
    expect(formatDuration(0)).toBe('0s')
    expect(formatDuration(45)).toBe('45s')
    expect(formatDuration(125)).toBe('2m 5s')
    expect(formatDuration(3720)).toBe('1h 2m')
  })

  it('slugifies titles into DNS-safe labels', () => {
    expect(slugify('PostgreSQL Primary Failover!')).toBe('postgresql-primary-failover')
  })
})
