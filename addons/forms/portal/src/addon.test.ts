import { describe, expect, it } from 'vitest'
import {
  buildDemoSeed,
  elementTag,
  formatDuration,
  isFieldVisible,
  newFormObject,
  slugifyFormName,
  type FormField,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses console-provided tag or falls back to railgrid-addon-forms', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-forms-abc123' }))).toBe('railgrid-addon-forms-abc123')
    expect(elementTag(null)).toBe('railgrid-addon-forms')
  })
})

describe('isFieldVisible', () => {
  const fields: FormField[] = [
    { key: 'uses_saas', label: 'Uses SaaS?', type: 'boolean' },
    { key: 'tool', label: 'Which tool?', type: 'select', options: ['Typeform', 'Other'], showIfField: 'uses_saas', showIfEquals: 'true' },
    { key: 'other_name', label: 'Specify tool', type: 'text', showIfField: 'tool', showIfEquals: 'Other' },
  ]

  it('evaluates direct and chained conditional rules', () => {
    expect(isFieldVisible(fields[0], fields, {})).toBe(true)
    expect(isFieldVisible(fields[1], fields, { uses_saas: false })).toBe(false)
    expect(isFieldVisible(fields[1], fields, { uses_saas: true })).toBe(true)
    expect(isFieldVisible(fields[2], fields, { uses_saas: true, tool: 'Typeform' })).toBe(false)
    expect(isFieldVisible(fields[2], fields, { uses_saas: true, tool: 'Other' })).toBe(true)
    expect(isFieldVisible(fields[2], fields, { uses_saas: false, tool: 'Other' })).toBe(false)
  })
})

describe('helpers & seed', () => {
  it('slugifies titles and builds Form objects', () => {
    expect(slugifyFormName('Customer Onboarding Survey!')).toBe('customer-onboarding-survey')
    const obj = newFormObject('nps', {
      title: 'NPS',
      status: 'published',
      fields: [{ key: 'plan', label: 'Plan', type: 'select', options: [' Pro ', ''] }],
    })
    expect(obj.apiVersion).toBe('forms.samples.railgrid.ai/v1alpha1')
    expect(obj.kind).toBe('Form')
    expect(obj.spec?.fields?.[0].options).toEqual(['Pro'])
  })

  it('formats durations cleanly', () => {
    expect(formatDuration(0)).toBe('0s')
    expect(formatDuration(45)).toBe('45s')
    expect(formatDuration(125)).toBe('2m 5s')
  })

  it('ships 3 realistic demo forms with submissions', () => {
    const seed = buildDemoSeed()
    expect(seed.map(s => s.name)).toEqual([
      'customer-onboarding-survey',
      'security-intake-request',
      'product-nps-pulse',
    ])
    for (const s of seed) {
      expect(s.spec.fields?.length).toBeGreaterThan(3)
      expect(s.submissions.length).toBeGreaterThan(2)
    }
  })
})
