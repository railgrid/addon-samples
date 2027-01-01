import { describe, expect, it } from 'vitest'
import {
  BUILD_NAME,
  GROUP,
  VERSION,
  elementTag,
  formatCompactCountdown,
  formatCurrencyCompact,
  formatDuration,
  formatRelativeTime,
  formatSLACountdown,
  initialsFor,
  newReplyMacro,
  newSupportQueue,
  newTicket,
  parseTags,
  resourceStatus,
  slaLabel,
  slaTone,
  slugifyName,
  ticketPriorityLabel,
  ticketPriorityTone,
  ticketSLAUrgency,
  ticketStatusLabel,
  ticketStatusTone,
  type SupportQueue,
} from './addon'

describe('addon constants and elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses helpdesk.samples.railgrid.ai/v1alpha1 and resolves elementTag', () => {
    expect(GROUP).toBe('helpdesk.samples.railgrid.ai')
    expect(VERSION).toBe('v1alpha1')
    expect(BUILD_NAME).toBe('helpdesk')
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-helpdesk-123' }))).toBe(
      'railgrid-addon-helpdesk-123',
    )
    expect(elementTag(null)).toBe('railgrid-addon-helpdesk')
  })
})

describe('formatting and display helpers', () => {
  it('slugifies names and parses unique tags', () => {
    expect(slugifyName('SSO SAML Assertion Failing!!')).toBe('sso-saml-assertion-failing')
    expect(slugifyName('   ', 'fallback')).toBe('fallback')
    expect(parseTags('auth, oidc\nwebhooks,, auth ')).toEqual(['auth', 'oidc', 'webhooks'])
  })

  it('formats durations and SLA countdowns', () => {
    expect(formatDuration(undefined)).toBe('—')
    expect(formatDuration(0)).toBe('—')
    expect(formatDuration(45)).toBe('45s')
    expect(formatDuration(900)).toBe('15m')
    expect(formatDuration(5400)).toBe('1h 30m')
    expect(formatDuration(90000)).toBe('1d 1h')

    const now = new Date('2026-12-07T10:00:00Z')
    expect(formatSLACountdown('2026-12-07T10:15:00Z', now)).toBe('Due in 15m')
    expect(formatSLACountdown('2026-12-07T09:45:00Z', now)).toBe('Overdue 15m')
    expect(formatSLACountdown('2026-12-07T10:00:00Z', now)).toBe('Due now')
    expect(formatSLACountdown(undefined, now)).toBe('—')

    expect(formatCompactCountdown('2026-12-07T10:15:00Z', now)).toBe('15m')
    expect(formatCompactCountdown('2026-12-07T09:45:00Z', now)).toBe('-15m')
    expect(formatCompactCountdown('2026-12-07T10:00:00Z', now)).toBe('Now')
    expect(formatRelativeTime('2026-12-07T09:59:30Z', now)).toBe('now')
    expect(formatRelativeTime('2026-12-07T09:15:00Z', now)).toBe('45m')
    expect(formatRelativeTime('2026-12-05T10:00:00Z', now)).toBe('2d')
    expect(formatCurrencyCompact(185000)).toBe('$185k')
    expect(formatCurrencyCompact(1460000)).toBe('$1.5M')
    expect(initialsFor('Claire Vance', 'claire@northstar.dev')).toBe('CV')
    expect(initialsFor(undefined, 'devon@acme.io')).toBe('DA')

    expect(ticketSLAUrgency({ status: 'open', slaBreached: true }, now)).toBe('breached')
    expect(ticketSLAUrgency({ status: 'open', slaBreached: false, firstResponseDueAt: '2026-12-07T10:20:00Z' }, now)).toBe('risk')
    expect(ticketSLAUrgency({ status: 'open', slaBreached: false, firstResponseDueAt: '2026-12-07T11:30:00Z' }, now)).toBe('ok')
    expect(ticketSLAUrgency({ status: 'resolved', slaBreached: false }, now)).toBe('met')
    expect(ticketSLAUrgency({ status: 'open', slaBreached: false, firstResponseAt: '2026-12-07T09:50:00Z', resolutionDueAt: '2026-12-07T09:55:00Z' }, now)).toBe('breached')
  })

  it('maps status, priority, and SLA labels and tones', () => {
    expect(ticketStatusLabel('open')).toBe('Open')
    expect(ticketStatusTone('open')).toBe('warning')
    expect(ticketStatusTone('resolved')).toBe('success')

    expect(ticketPriorityLabel('urgent')).toBe('Urgent')
    expect(ticketPriorityTone('urgent')).toBe('danger')
    expect(ticketPriorityTone('high')).toBe('warning')

    expect(slaLabel(true, 'open')).toBe('SLA Breached')
    expect(slaTone(true, 'open')).toBe('danger')
    expect(slaLabel(false, 'resolved')).toBe('SLA Met')
    expect(slaLabel(false, 'open')).toBe('On Track')
  })
})

describe('resourceStatus and constructors', () => {
  const queue = (generation: number, observed: number, ready?: string, deleting = false): SupportQueue => ({
    metadata: {
      name: 'platform-support',
      generation,
      ...(deleting ? { deletionTimestamp: '2026-12-07T10:00:00Z' } : {}),
    },
    status: {
      observedGeneration: observed,
      conditions: ready ? [{ type: 'Ready', status: ready }] : [],
    },
  })

  it('computes Ready, Pending, Failed, and Deleting', () => {
    expect(resourceStatus(queue(2, 2, 'True'))).toBe('Ready')
    expect(resourceStatus(queue(3, 2, 'True'))).toBe('Pending')
    expect(resourceStatus(queue(1, 0))).toBe('Pending')
    expect(resourceStatus(queue(1, 0, 'False'))).toBe('Failed')
    expect(resourceStatus(queue(2, 2, 'True', true))).toBe('Deleting')
  })

  it('builds SupportQueue, Ticket, and ReplyMacro payloads', () => {
    expect(
      newSupportQueue('platform-support', {
        displayName: 'Platform Engineering',
        firstResponseSLASeconds: 900,
      }),
    ).toEqual({
      apiVersion: 'helpdesk.samples.railgrid.ai/v1alpha1',
      kind: 'SupportQueue',
      metadata: { name: 'platform-support' },
      spec: { displayName: 'Platform Engineering', firstResponseSLASeconds: 900 },
    })

    expect(
      newTicket('tkt-1', {
        queueRef: 'platform-support',
        subject: 'Help',
        requesterEmail: 'a@b.io',
      }),
    ).toEqual({
      apiVersion: 'helpdesk.samples.railgrid.ai/v1alpha1',
      kind: 'Ticket',
      metadata: { name: 'tkt-1' },
      spec: { queueRef: 'platform-support', subject: 'Help', requesterEmail: 'a@b.io' },
    })

    expect(
      newReplyMacro('ack', {
        title: 'Ack',
        body: 'Looking into it.',
        setStatus: 'pending',
      }),
    ).toEqual({
      apiVersion: 'helpdesk.samples.railgrid.ai/v1alpha1',
      kind: 'ReplyMacro',
      metadata: { name: 'ack' },
      spec: { title: 'Ack', body: 'Looking into it.', setStatus: 'pending' },
    })
  })
})
