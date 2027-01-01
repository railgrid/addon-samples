import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'

const app = readFileSync(new URL('./App.vue', import.meta.url), 'utf8')
const studio = readFileSync(new URL('./views/StudioView.vue', import.meta.url), 'utf8')

describe('Canonical WorkbenchHeader integration', () => {
  it('provides workbench chrome from App.vue', () => {
    expect(app).toContain("import { provideWorkbenchChrome } from '@portal/portalkit/workbenchChrome'")
    expect(app).toContain('provideWorkbenchChrome(() => props.ctx)')
  })

  it('mounts @portal/portalkit/WorkbenchHeader.vue directly inside StudioView without Teleport', () => {
    expect(studio).toContain("import WorkbenchHeader from '@portal/portalkit/WorkbenchHeader.vue'")
    expect(studio).toContain('<WorkbenchHeader')
    expect(studio).toContain(':focus-mode="isFocus"')
    expect(studio).toContain('mobile-nav="auto"')
    expect(studio).toContain("@back=\"go('videoprojects')\"")
    expect(studio).not.toContain('../components/WorkbenchHeader.vue')
    expect(studio).not.toContain('<Teleport')
  })
})
