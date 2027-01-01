import { describe, expect, it } from 'vitest'
import { elementTag, endpointStatus, formatJSON, newWebhookEndpoint, parseEventFilter, type WebhookEndpoint } from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses data-railgrid-element or falls back to webhook-router build name', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-custom-123' }))).toBe('railgrid-addon-custom-123')
    expect(elementTag(null)).toBe('railgrid-addon-webhook-router')
  })
})

describe('endpointStatus', () => {
  const ep = (generation: number, observed: number, ready?: string, enabled = true): WebhookEndpoint => ({
    metadata: { name: 'stripe', generation },
    spec: { source: 'stripe', enabled },
    status: { observedGeneration: observed, conditions: ready ? [{ type: 'Ready', status: ready }] : [] },
  })
  it('derives Ready, Pending, Failed, and Disabled states', () => {
    expect(endpointStatus(ep(2, 2, 'True'))).toBe('Ready')
    expect(endpointStatus(ep(3, 2, 'True'))).toBe('Pending')
    expect(endpointStatus(ep(1, 1, 'False'))).toBe('Failed')
    expect(endpointStatus(ep(1, 1, 'True', false))).toBe('Disabled')
  })
})

describe('helpers', () => {
  it('parses event filters from commas and newlines without duplicates', () => {
    expect(parseEventFilter('invoice.*, charge.failed\ninvoice.* , ')).toEqual(['invoice.*', 'charge.failed'])
  })

  it('builds a valid WebhookEndpoint manifest', () => {
    expect(
      newWebhookEndpoint({
        name: 'stripe-prod',
        displayName: 'Stripe Production',
        source: 'stripe',
        signatureAlgorithm: 'hmac-sha256',
        secretRef: 'stripe-secret',
        eventFilter: ['invoice.*'],
        targetNote: 'Finance workflow',
      }),
    ).toEqual({
      apiVersion: 'webhooks.samples.railgrid.ai/v1alpha1',
      kind: 'WebhookEndpoint',
      metadata: { name: 'stripe-prod' },
      spec: {
        displayName: 'Stripe Production',
        source: 'stripe',
        signatureHeader: 'X-Signature-256',
        signatureAlgorithm: 'hmac-sha256',
        secretRef: 'stripe-secret',
        eventFilter: ['invoice.*'],
        targetNote: 'Finance workflow',
        enabled: true,
      },
    })
  })

  it('pretty-prints JSON payloads and falls back safely for raw strings', () => {
    expect(formatJSON('{"a":1}')).toBe('{\n  "a": 1\n}')
    expect(formatJSON('not-json')).toBe('not-json')
    expect(formatJSON('')).toBe('{}')
  })
})
