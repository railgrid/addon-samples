import { describe, expect, it } from 'vitest'
import {
  buildDemoSeed,
  buildPageTree,
  elementTag,
  estimateReadingMinutes,
  extractLinks,
  newDocPage,
  pageStateLabel,
  pluralize,
  slugify,
} from './addon'

describe('addon helpers', () => {
  it('pluralizes labels correctly', () => {
    expect(pluralize(0, 'page')).toBe('0 pages')
    expect(pluralize(1, 'page')).toBe('1 page')
    expect(pluralize(4, 'page')).toBe('4 pages')
    expect(pluralize(1, 'entry', 'entries')).toBe('1 entry')
    expect(pluralize(2, 'entry', 'entries')).toBe('2 entries')
  })

  it('estimates reading time in minutes', () => {
    expect(estimateReadingMinutes('')).toBe(0)
    expect(estimateReadingMinutes('hello world')).toBe(1)
    expect(estimateReadingMinutes(Array(420).fill('word').join(' '))).toBe(3)
  })

  it('extracts unique wiki links', () => {
    expect(extractLinks('See [[alpha]] and [[beta|Beta Doc]] and [[ALPHA]]')).toEqual(['alpha', 'beta'])
    expect(extractLinks('no links here')).toEqual([])
  })

  it('builds a cycle-safe page hierarchy', () => {
    const pages = [
      newDocPage({ name: 'root', title: 'Root', spaceRef: 'eng' }),
      newDocPage({ name: 'child', title: 'Child', spaceRef: 'eng', parentPageRef: 'root' }),
      newDocPage({ name: 'cyc-a', title: 'Cycle A', spaceRef: 'eng', parentPageRef: 'cyc-b' }),
      newDocPage({ name: 'cyc-b', title: 'Cycle B', spaceRef: 'eng', parentPageRef: 'cyc-a' }),
      newDocPage({ name: 'orphan', title: 'Orphan', spaceRef: 'eng', parentPageRef: 'missing' }),
    ]
    const tree = buildPageTree(pages)
    expect(tree.map(n => n.page.metadata.name).sort()).toEqual(['cyc-a', 'cyc-b', 'orphan', 'root'])
    const root = tree.find(n => n.page.metadata.name === 'root')
    expect(root?.children.map(c => c.page.metadata.name)).toEqual(['child'])
  })

  it('slugifies titles and derives default element tag', () => {
    expect(slugify('Hello, World! v2.0')).toBe('hello-world-v2-0')
    expect(elementTag(null)).toBe('railgrid-addon-wiki')
    expect(elementTag({ getAttribute: () => 'custom-wiki-el' })).toBe('custom-wiki-el')
  })

  it('provides demo seed with 3 spaces and 6 pages', () => {
    const seed = buildDemoSeed()
    expect(seed.spaces).toHaveLength(3)
    expect(seed.pages).toHaveLength(6)
    expect(pageStateLabel(seed.pages[0].page)).toBe('Published')
  })
})
