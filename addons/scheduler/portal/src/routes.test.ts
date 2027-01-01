import { describe, expect, it } from 'vitest'
import { parseRoute, routePath } from './routes'

describe('routes', () => {
  it('parses all scheduler routes', () => {
    expect(parseRoute('')).toEqual({ page: 'events' })
    expect(parseRoute('events')).toEqual({ page: 'events' })
    expect(parseRoute('events/product-discovery-30')).toEqual({ page: 'event-detail', name: 'product-discovery-30' })
    expect(parseRoute('schedules')).toEqual({ page: 'schedules' })
    expect(parseRoute('schedules/core-hours-pt')).toEqual({ page: 'schedules', focusName: 'core-hours-pt' })
    expect(parseRoute('bookings')).toEqual({ page: 'bookings' })
  })

  it('formats route paths', () => {
    expect(routePath({ page: 'events' })).toBe('events')
    expect(routePath({ page: 'event-detail', name: 'intro-30' })).toBe('events/intro-30')
    expect(routePath({ page: 'schedules' })).toBe('schedules')
    expect(routePath({ page: 'schedules', focusName: 'core-hours-pt' })).toBe('schedules/core-hours-pt')
    expect(routePath({ page: 'bookings' })).toBe('bookings')
  })
})
