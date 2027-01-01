import { describe, expect, it } from 'vitest'
import {
  elementTag,
  formatScore,
  newCampaignObject,
  newSurveyObject,
  parseTags,
  pluralize,
  scaleValues,
  scoreTone,
  slugify,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses the console attribute or defaults to railgrid-addon-surveys', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-surveys-1234' }))).toBe('railgrid-addon-surveys-1234')
    expect(elementTag(null)).toBe('railgrid-addon-surveys')
  })
})

describe('scoring helpers', () => {
  it('formats exact NPS, CSAT, and CES scores', () => {
    expect(formatScore('nps', 42, 10)).toBe('+42')
    expect(formatScore('nps', -15, 4)).toBe('-15')
    expect(formatScore('nps', 0, 0)).toBe('—')
    expect(formatScore('csat', 80, 5)).toBe('80%')
    expect(formatScore('ces', 67, 3)).toBe('67%')
  })

  it('returns correct score tones and scales', () => {
    expect(scoreTone('nps', 40, 5)).toBe('good')
    expect(scoreTone('nps', 10, 5)).toBe('warn')
    expect(scoreTone('nps', -5, 5)).toBe('bad')
    expect(scoreTone('csat', 80, 5)).toBe('good')
    expect(scoreTone('ces', 45, 5)).toBe('bad')
    expect(scaleValues('nps')).toHaveLength(11)
    expect(scaleValues('csat')).toEqual([1, 2, 3, 4, 5])
    expect(scaleValues('ces')).toEqual([1, 2, 3, 4, 5, 6, 7])
  })

  it('pluralizes and parses tags/slugs cleanly', () => {
    expect(pluralize(1, 'response')).toBe('1 response')
    expect(pluralize(4, 'response')).toBe('4 responses')
    expect(parseTags('Speed, onboarding\nspeed, UX ')).toEqual(['speed', 'onboarding', 'ux'])
    expect(slugify('Q4 Product NPS Pulse!')).toBe('q4-product-nps-pulse')
  })

  it('builds Survey and Campaign CR objects', () => {
    expect(
      newSurveyObject({
        name: 'q4-nps',
        title: 'Q4 NPS',
        prompt: 'Recommend?',
        type: 'nps',
        tags: ['quarterly'],
      }),
    ).toEqual({
      apiVersion: 'surveys.samples.railgrid.ai/v1alpha1',
      kind: 'Survey',
      metadata: { name: 'q4-nps' },
      spec: {
        title: 'Q4 NPS',
        prompt: 'Recommend?',
        type: 'nps',
        state: 'draft',
        segmentLabel: undefined,
        owner: undefined,
        followUpPrompt: undefined,
        allowAnonymous: true,
        tags: ['quarterly'],
      },
    })

    expect(
      newCampaignObject({
        name: 'inapp',
        displayName: 'In-App Banner',
        surveyRef: 'q4-nps',
        channel: 'in-app',
        state: 'active',
        targetResponses: 20,
      }).kind,
    ).toBe('Campaign')
  })
})
