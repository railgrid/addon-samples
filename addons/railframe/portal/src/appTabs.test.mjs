import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'

const app = readFileSync(new URL('./App.vue', import.meta.url), 'utf8')

describe('Railframe section tabs', () => {
  it('wires primary Tabs to activeSectionTab and omits top-level Studio tab & Teleport', () => {
    expect(app).toContain("import Tabs, { type PortalTabItem } from '@portal/portalkit/Tabs.vue'")
    expect(app).toMatch(/import\s*\{[^}]*\bactiveSectionTab\b[^}]*\}\s*from\s*'\.\/routes'/)
    expect(app).toMatch(/href:\s*href\('videoprojects'\)/)
    expect(app).toMatch(/href:\s*href\('renders'\)/)
    expect(app).not.toMatch(/href:\s*href\('studio'\)/)
    expect(app).not.toContain('<Teleport')
    expect(app).not.toContain('rf-studio-topbar')
    const tabsTag = app.match(/<Tabs\b[\s\S]*?\/>/g)?.find(tag => tag.includes(':tabs="tabs"'))
    expect(tabsTag).toBeDefined()
    expect(tabsTag).toContain('v-if="activeTab"')
    expect(tabsTag).toContain(':active="activeTab"')
    expect(tabsTag).toContain('@select="(id: string) => go(id)"')
    expect(tabsTag).not.toContain('k-tabs--compact')
    expect(tabsTag).not.toContain('k-tabs--secondary')
    expect(tabsTag).not.toMatch(/:?variant\s*=\s*["'][^"']*secondary/)
  })
})
