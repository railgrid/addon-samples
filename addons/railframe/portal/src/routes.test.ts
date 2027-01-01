import { describe, expect, it } from 'vitest'
import { activeSectionTab, parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses list, create, detail, studio, and renders pages', () => {
    expect(parseRoute('')).toEqual({ page: 'list' })
    expect(parseRoute(undefined)).toEqual({ page: 'list' })
    expect(parseRoute('studio')).toEqual({ page: 'list' })
    expect(parseRoute('studio/launch-reel')).toEqual({ page: 'studio', name: 'launch-reel' })
    expect(parseRoute('videoprojects')).toEqual({ page: 'list' })
    expect(parseRoute('new')).toEqual({ page: 'create' })
    expect(parseRoute('videoprojects/launch-reel')).toEqual({ page: 'detail', name: 'launch-reel' })
    expect(parseRoute('videoprojects/launch-reel?tab=x')).toEqual({ page: 'detail', name: 'launch-reel' })
    expect(parseRoute('renders')).toEqual({ page: 'renders' })
    expect(parseRoute('somewhere/else/entirely')).toEqual({ page: 'list' })
    expect(parseRoute('videoprojects/%E0%A4%A')).toEqual({ page: 'list' })
    expect(parseRoute('studio/%E0%A4%A')).toEqual({ page: 'list' })
  })

  it('round-trips every route', () => {
    const routes: Route[] = [
      { page: 'studio', name: 'launch-reel' },
      { page: 'list' },
      { page: 'create' },
      { page: 'detail', name: 'a-b' },
      { page: 'renders' },
    ]
    for (const route of routes) expect(parseRoute(routePath(route))).toEqual(route)
  })

  it('names the pages and the resource route spec.ui declares', () => {
    expect(routePath({ page: 'studio', name: 'x' })).toBe('studio/x')
    expect(routePath({ page: 'list' })).toBe('videoprojects')
    expect(routePath({ page: 'create' })).toBe('new')
    expect(routePath({ page: 'detail', name: 'x' })).toBe('videoprojects/x')
    expect(routePath({ page: 'renders' })).toBe('renders')
  })

  it('maps top-level routes to section tabs and hides tabs on studio/create/detail', () => {
    expect(activeSectionTab({ page: 'list' })).toBe('videoprojects')
    expect(activeSectionTab({ page: 'renders' })).toBe('renders')
    expect(activeSectionTab({ page: 'studio', name: 'launch-reel' })).toBeNull()
    expect(activeSectionTab({ page: 'create' })).toBeNull()
    expect(activeSectionTab({ page: 'detail', name: 'launch-reel' })).toBeNull()
  })
})
