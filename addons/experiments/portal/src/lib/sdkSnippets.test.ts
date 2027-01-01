import { describe, expect, it } from 'vitest'
import { buildSDKSnippets } from './sdkSnippets'

describe('buildSDKSnippets', () => {
  it('generates TypeScript, Go, and curl snippets with exact experiment paths, variants, and zero hardcoded tokens', () => {
    const snippets = buildSDKSnippets({
      experimentName: 'one-click-checkout',
      cluster: '24l9m9a7gl657q33',
      featureFlagKey: 'ff_one_click_checkout_drawer',
      primaryMetricRef: 'checkout-conversion',
      variants: [
        { key: 'control', name: '3-Step Modal', weight: 50, isControl: true },
        { key: 'drawer', name: 'Inline Drawer', weight: 50 },
      ],
    })

    // TypeScript snippet checks
    expect(snippets.typescript).toContain('ff_one_click_checkout_drawer')
    expect(snippets.typescript).toContain('/clusters/24l9m9a7gl657q33/apis/experiments.samples.railgrid.ai/v1alpha1/assign')
    expect(snippets.typescript).toContain('/clusters/24l9m9a7gl657q33/apis/experiments.samples.railgrid.ai/v1alpha1/experiments/one-click-checkout/record-event')
    expect(snippets.typescript).toContain('case "control":')
    expect(snippets.typescript).toContain('case "drawer":')
    expect(snippets.typescript).toContain('checkout-conversion')
    expect(snippets.typescript).not.toMatch(/Bearer\s+[A-Za-z0-9._-]{20,}/)

    // Go snippet checks
    expect(snippets.go).toContain('os.Getenv("RAILGRID_TOKEN")')
    expect(snippets.go).toContain('os.Getenv("RAILGRID_API_BASE")')
    expect(snippets.go).toContain('experimentName = "one-click-checkout"')
    expect(snippets.go).toContain('primaryMetric  = "checkout-conversion"')
    expect(snippets.go).toContain('case "drawer":')

    // curl snippet checks
    expect(snippets.curl).toContain('${RAILGRID_TOKEN:?}')
    expect(snippets.curl).toContain('${RAILGRID_API_BASE:?}')
    expect(snippets.curl).toContain("/experiments/one-click-checkout/record-event")
    expect(snippets.curl).toContain('"variantKey":"drawer"')
    expect(snippets.curl).toContain('"metricName":"checkout-conversion"')
  })

  it('safely escapes special quotes and falls back cleanly when optional fields are missing', () => {
    const snippets = buildSDKSnippets({
      experimentName: "checkout's-test",
      variants: [],
    })
    expect(snippets.typescript).toContain('"<workspace-cluster>"'.replace(/"/g, '') ? '%3Cworkspace-cluster%3E' : '')
    expect(snippets.typescript).toContain('case "control":')
    expect(snippets.typescript).toContain('case "treatment":')
    // Single quote inside experiment name must be shell-escaped safely in curl
    expect(snippets.curl).toContain("experiment='checkout'\\''s-test'")
  })
})
