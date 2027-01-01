import { describe, expect, it } from 'vitest'
import { elementTag, formatARR, slugify, statusBadgeLabel } from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses data-railgrid-element when supplied, else the feedback-board build name', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-fb-0123456789ab' }))).toBe('railgrid-addon-fb-0123456789ab')
    expect(elementTag(null)).toBe('railgrid-addon-feedback-board')
  })
})

describe('formatting helpers', () => {
  it('formats ARR cents cleanly', () => {
    expect(formatARR(0)).toBe('$0')
    expect(formatARR(50000)).toBe('$500')
    expect(formatARR(12500000)).toBe('$125k')
    expect(formatARR(150000000)).toBe('$1.5M')
  })

  it('slugifies titles to DNS labels', () => {
    expect(slugify('  SAML SSO & SCIM Provisioning! ')).toBe('saml-sso-scim-provisioning')
  })

  it('maps status codes to display labels', () => {
    expect(statusBadgeLabel('under-review')).toBe('Under Review')
    expect(statusBadgeLabel('in-progress')).toBe('In Progress')
    expect(statusBadgeLabel('shipped')).toBe('Shipped')
  })
})
