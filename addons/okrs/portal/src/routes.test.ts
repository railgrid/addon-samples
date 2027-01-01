import { describe, expect, it } from 'vitest'
import { objectivePath, parseRoute } from './routes'

describe('routes', () => {
  it('defaults to alignment', () => {
    expect(parseRoute('')).toEqual({ page: 'alignment' })
    expect(parseRoute(null)).toEqual({ page: 'alignment' })
    expect(parseRoute('alignment')).toEqual({ page: 'alignment' })
  })

  it('parses cycles and objective detail paths', () => {
    expect(parseRoute('cycles')).toEqual({ page: 'cycles' })
    expect(parseRoute('objectives/obj-enterprise-growth')).toEqual({
      page: 'objective',
      name: 'obj-enterprise-growth',
    })
    expect(objectivePath('obj-enterprise-growth')).toBe('objectives/obj-enterprise-growth')
  })
})
