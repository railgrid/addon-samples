import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { newReplyMacro, newSupportQueue, newTicket, type TicketStatus } from './addon'
import type { HelpdeskAPI } from './api'

export interface SeedDemoResult {
  queuesCreated: number
  macrosCreated: number
  ticketsCreated: number
  messagesAdded: number
}

async function createIdempotent<T>(fn: () => Promise<T>): Promise<boolean> {
  try {
    await fn()
    return true
  } catch (err) {
    if (isKubeAlreadyExists(err)) return false
    throw err
  }
}

export async function seedDemoWorkspace(api: HelpdeskAPI): Promise<SeedDemoResult> {
  let queuesCreated = 0
  let macrosCreated = 0
  let ticketsCreated = 0
  let messagesAdded = 0

  const queues = [
    newSupportQueue('platform-support', {
      displayName: 'Platform Engineering',
      description: 'Auth, Kubernetes runtime, webhooks, and API incident triage.',
      defaultAssignee: 'devon@acme.io',
      routingTags: ['auth', 'oidc', 'webhooks', 'api'],
      firstResponseSLASeconds: 900,
      resolutionSLASeconds: 10800,
    }),
    newSupportQueue('billing-ops', {
      displayName: 'Billing & Subscriptions',
      description: 'Invoices, seat proration, duplicate charges, and refund approvals.',
      defaultAssignee: 'maya@acme.io',
      routingTags: ['billing', 'refunds', 'invoices', 'seats'],
      firstResponseSLASeconds: 1800,
      resolutionSLASeconds: 14400,
    }),
  ]

  for (const queue of queues) {
    if (await createIdempotent(() => api.createQueue(queue))) queuesCreated++
  }

  const macros = [
    newReplyMacro('ack-investigating', {
      title: 'Acknowledge & Investigating',
      queueRef: 'platform-support',
      setStatus: 'pending',
      tags: ['triaged'],
      body: 'Hi there — thanks for flagging this. Our platform engineers reproduced the behavior and are actively investigating. We will share an update here within 30 minutes.',
    }),
    newReplyMacro('refund-approved', {
      title: 'Duplicate Charge Refunded',
      queueRef: 'billing-ops',
      setStatus: 'resolved',
      tags: ['refund-issued'],
      body: 'We confirmed the duplicate invoice charge and initiated a full refund to your original payment method. Funds typically settle within 3–5 business days.',
    }),
    newReplyMacro('sso-metadata-checklist', {
      title: 'SSO OIDC Verification Checklist',
      queueRef: 'platform-support',
      setStatus: 'pending',
      tags: ['sso', 'oidc'],
      body: 'Could you verify that your IdP redirect URI matches your workspace callback exactly with no trailing slash? Once confirmed, share the request ID from a fresh login attempt so we can trace it.',
    }),
  ]

  for (const macro of macros) {
    if (await createIdempotent(() => api.createMacro(macro))) macrosCreated++
  }

  const demoTickets = [
    {
      name: 'tkt-prod-oidc-loop',
      spec: {
        queueRef: 'platform-support',
        subject: 'OIDC login redirect loop after workspace SSO rotation',
        description: 'After rotating our Okta client secret this morning, EU engineers hit a 302 redirect loop between /auth/callback and /login.',
        requesterEmail: 'claire@northstar.dev',
        requesterName: 'Claire Vance',
        priority: 'urgent' as const,
        status: 'open' as const,
        assignee: 'devon@acme.io',
        tags: ['auth', 'oidc', 'production'],
      },
      messages: [
        {
          author: 'claire@northstar.dev',
          visibility: 'public' as const,
          body: 'Happening across Chrome and Firefox in eu-west. Happy to jump on a screen share if helpful.',
        },
        {
          author: 'devon@acme.io',
          visibility: 'internal' as const,
          body: 'Checked ingress logs — PKCE verifier cookie SameSite=Lax is dropped during cross-site IdP POST redirect. Preparing hotfix config.',
        },
      ],
    },
    {
      name: 'tkt-duplicate-invoice-april',
      spec: {
        queueRef: 'billing-ops',
        subject: 'Charged twice for Enterprise seat renewal (#INV-4092)',
        description: 'Our corporate card statement shows two identical $1,440 charges four minutes apart on April 14.',
        requesterEmail: 'finance@initech.io',
        requesterName: 'Marcus Chen',
        priority: 'high' as const,
        status: 'open' as const,
        assignee: 'maya@acme.io',
        tags: ['billing', 'duplicate-charge'],
      },
      messages: [
        {
          author: 'maya@acme.io',
          visibility: 'public' as const,
          body: 'Hi Marcus, I am pulling the Stripe ledger for #INV-4092 right now and will confirm the refund status shortly.',
        },
        {
          author: 'maya@acme.io',
          visibility: 'internal' as const,
          body: 'Verified idempotency key mismatch on retry; charge ch_3Q9x is eligible for immediate full refund.',
        },
      ],
    },
    {
      name: 'tkt-webhook-latency-spike',
      spec: {
        queueRef: 'platform-support',
        subject: 'Webhook delivery p99 jumped to 18s in us-east',
        description: 'Starting at 03:15 UTC, signed webhook callbacks to our ingestion endpoint began timing out at 10s.',
        requesterEmail: 'ops@kestrelcloud.com',
        requesterName: 'Priya Nair',
        priority: 'high' as const,
        status: 'pending' as const,
        assignee: 'devon@acme.io',
        tags: ['webhooks', 'latency'],
      },
      messages: [
        {
          author: 'devon@acme.io',
          visibility: 'public' as const,
          macroRef: 'ack-investigating',
          body: 'Hi Priya — we isolated elevated queue depth on the us-east-1b dispatcher shards and are scaling workers now.',
        },
        {
          author: 'devon@acme.io',
          visibility: 'internal' as const,
          body: 'Batch retry storm from tenant-884 saturated worker pool; rate limiter patch queued.',
        },
      ],
    },
    {
      name: 'tkt-csv-export-tz',
      spec: {
        queueRef: 'platform-support',
        subject: 'Audit log CSV export timestamps rendered in UTC instead of org timezone',
        description: 'Monthly compliance export outputs Z timestamps regardless of workspace locale setting.',
        requesterEmail: 'data@lumenworks.co',
        requesterName: 'Samir Patel',
        priority: 'normal' as const,
        status: 'resolved' as const,
        assignee: 'alex@acme.io',
        tags: ['exports', 'csv'],
      },
      targetStatus: 'resolved' as TicketStatus,
      messages: [
        {
          author: 'alex@acme.io',
          visibility: 'public' as const,
          body: 'Audit CSV exports intentionally remain in canonical UTC ISO-8601 for SOC2 verification, and we added a `local_timestamp` column in today’s release.',
        },
      ],
      csat: { rating: 5, comment: 'Super clear explanation and fast turnaround!' },
    },
    {
      name: 'tkt-seat-proration-question',
      spec: {
        queueRef: 'billing-ops',
        subject: 'Clarify mid-cycle seat proration on annual contract',
        description: 'Can you confirm whether adding 5 temporary contractors mid-month bills pro-rata?',
        requesterEmail: 'ops@veridian.ai',
        requesterName: 'Hannah Brooks',
        priority: 'low' as const,
        status: 'closed' as const,
        assignee: 'maya@acme.io',
        tags: ['billing', 'seats'],
      },
      targetStatus: 'closed' as TicketStatus,
      messages: [
        {
          author: 'maya@acme.io',
          visibility: 'public' as const,
          body: 'Yes! Additional seats added mid-cycle are billed strictly pro-rata to the day, and unused contractor seats removed before renewal are credited automatically.',
        },
      ],
      csat: { rating: 5, comment: 'Helpful breakdown.' },
    },
  ]

  for (const item of demoTickets) {
    const created = await createIdempotent(() => api.createTicket(newTicket(item.name, item.spec)))
    if (created) ticketsCreated++

    const existing = await api.messages(item.name)
    if (existing.total === 0) {
      for (const msg of item.messages) {
        await api.reply(item.name, msg)
        messagesAdded++
      }
    }

    if (item.targetStatus && created) {
      await api.transition(item.name, item.targetStatus)
    }

    if (item.csat) {
      const current = await api.getTicket(item.name)
      if (!current.spec?.csatRating) {
        await api.rate(item.name, item.csat.rating, item.csat.comment)
      }
    }
  }

  return { queuesCreated, macrosCreated, ticketsCreated, messagesAdded }
}
