import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses all helpdesk pages and resource routes', () => {
    expect(parseRoute('')).toEqual({ page: 'inbox' })
    expect(parseRoute(undefined)).toEqual({ page: 'inbox' })
    expect(parseRoute('inbox')).toEqual({ page: 'inbox' })
    expect(parseRoute('tickets/tkt-prod-oidc')).toEqual({ page: 'ticket', name: 'tkt-prod-oidc' })
    expect(parseRoute('tickets/tkt-prod-oidc?tab=thread')).toEqual({ page: 'ticket', name: 'tkt-prod-oidc' })
    expect(parseRoute('queues')).toEqual({ page: 'queues' })
    expect(parseRoute('queues/platform-support')).toEqual({ page: 'queues', name: 'platform-support' })
    expect(parseRoute('macros')).toEqual({ page: 'macros' })
    expect(parseRoute('macros/ack-investigating')).toEqual({ page: 'macros', name: 'ack-investigating' })
    expect(parseRoute('metrics')).toEqual({ page: 'metrics' })
    expect(parseRoute('unknown/path')).toEqual({ page: 'inbox' })
    expect(parseRoute('tickets/%E0%A4%A')).toEqual({ page: 'inbox' })
    expect(parseRoute('queues/%E0%A4%A')).toEqual({ page: 'queues' })
    expect(parseRoute('macros/%E0%A4%A')).toEqual({ page: 'macros' })
  })

  it('round-trips every route shape', () => {
    const routes: Route[] = [
      { page: 'inbox' },
      { page: 'ticket', name: 'tkt-123' },
      { page: 'queues' },
      { page: 'queues', name: 'platform-support' },
      { page: 'macros' },
      { page: 'macros', name: 'ack-investigating' },
      { page: 'metrics' },
    ]
    for (const route of routes) {
      expect(parseRoute(routePath(route))).toEqual(route)
    }
  })

  it('matches main.go UI pages and resourceRoutes', () => {
    expect(routePath({ page: 'inbox' })).toBe('inbox')
    expect(routePath({ page: 'ticket', name: 'tkt-1' })).toBe('tickets/tkt-1')
    expect(routePath({ page: 'queues' })).toBe('queues')
    expect(routePath({ page: 'queues', name: 'q1' })).toBe('queues/q1')
    expect(routePath({ page: 'macros' })).toBe('macros')
    expect(routePath({ page: 'macros', name: 'm1' })).toBe('macros/m1')
    expect(routePath({ page: 'metrics' })).toBe('metrics')
  })
})
