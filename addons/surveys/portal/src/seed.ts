// 1-click demo workspace seeder creating 3 realistic surveys (NPS, CSAT, CES),
// 2 distribution campaigns, and 18 realistic responses across segments with
// verbatim comments and theme tags.
import { newCampaignObject, newSurveyObject } from './addon'
import type { SurveysAPI } from './api'

function daysAgoISO(daysAgo: number, hourUTC = 14): string {
  const d = new Date()
  d.setUTCDate(d.getUTCDate() - daysAgo)
  d.setUTCHours(hourUTC, 15, 0, 0)
  return d.toISOString().replace(/\.\d{3}Z$/, 'Z')
}

export async function seedDemoWorkspace(api: SurveysAPI): Promise<void> {
  const existing = await api.listSurveys()
  const existingNames = new Set(existing.map(s => s.metadata.name))

  const demoSurveys = [
    newSurveyObject({
      name: 'q4-product-nps',
      title: 'Q4 Product NPS Pulse',
      prompt: 'How likely are you to recommend our platform to a colleague or peer?',
      type: 'nps',
      segmentLabel: 'Account Tier',
      owner: 'product-team',
      followUpPrompt: 'What is the main reason for your score?',
      allowAnonymous: true,
      tags: ['quarterly', 'executive', 'retention'],
    }),
    newSurveyObject({
      name: 'support-ticket-csat',
      title: 'Support Resolution CSAT',
      prompt: 'How satisfied were you with the resolution of your support request?',
      type: 'csat',
      segmentLabel: 'Account Tier',
      owner: 'support-ops',
      followUpPrompt: 'Tell us how our team could have helped faster.',
      allowAnonymous: false,
      tags: ['support', 'sla'],
    }),
    newSurveyObject({
      name: 'onboarding-ces',
      title: 'Workspace Onboarding CES',
      prompt: 'How easy was it to set up your first workspace and invite your team?',
      type: 'ces',
      segmentLabel: 'Account Tier',
      owner: 'growth-eng',
      followUpPrompt: 'Which step felt easiest or most confusing?',
      allowAnonymous: true,
      tags: ['onboarding', 'activation'],
    }),
  ]

  for (const s of demoSurveys) {
    if (!existingNames.has(s.metadata.name)) {
      await api.createSurvey(s)
      await api.launchSurvey(s.metadata.name)
    }
  }

  const existingCampaigns = await api.listCampaigns()
  const existingCampaignNames = new Set(existingCampaigns.map(c => c.metadata.name))

  const demoCampaigns = [
    newCampaignObject({
      name: 'inapp-q4-nps',
      displayName: 'In-App Q4 NPS Banner',
      description: 'Targets active weekly users after 14 days in the console.',
      surveyRef: 'q4-product-nps',
      channel: 'in-app',
      audience: 'All active workspace admins',
      state: 'active',
      targetResponses: 12,
    }),
    newCampaignObject({
      name: 'post-ticket-digest',
      displayName: 'Post-Resolution CSAT Check',
      description: 'Follow-up survey triggered after closing P1/P2 support tickets.',
      surveyRef: 'support-ticket-csat',
      channel: 'email-digest',
      audience: 'Enterprise & SMB contacts',
      state: 'active',
      targetResponses: 8,
    }),
  ]

  for (const c of demoCampaigns) {
    if (!existingCampaignNames.has(c.metadata.name)) {
      await api.createCampaign(c)
    }
  }

  // 18 realistic responses across NPS (8), CSAT (5), CES (5).
  const responses: Array<{
    survey: string
    score: number
    segment: string
    respondent: string
    campaignRef?: string
    comment: string
    tags: string[]
    daysAgo: number
  }> = [
    // NPS (8 responses: 5 promoters, 1 passive, 2 detractors => +38 NPS)
    {
      survey: 'q4-product-nps',
      score: 10,
      segment: 'enterprise',
      respondent: 'maya@northstar.io',
      campaignRef: 'inapp-q4-nps',
      comment: 'Cut our weekly ops review time in half and eliminated three SaaS renewals.',
      tags: ['speed', 'consolidation'],
      daysAgo: 1,
    },
    {
      survey: 'q4-product-nps',
      score: 9,
      segment: 'enterprise',
      respondent: 'devon@helixbank.com',
      campaignRef: 'inapp-q4-nps',
      comment: 'Role-scoped workspaces gave security sign-off in a single afternoon.',
      tags: ['security', 'rbac'],
      daysAgo: 2,
    },
    {
      survey: 'q4-product-nps',
      score: 10,
      segment: 'smb',
      respondent: 'elena@brightlane.co',
      campaignRef: 'inapp-q4-nps',
      comment: 'Zero setup friction and crisp reporting dashboards out of the box.',
      tags: ['onboarding', 'reporting'],
      daysAgo: 3,
    },
    {
      survey: 'q4-product-nps',
      score: 9,
      segment: 'smb',
      respondent: 'marcus@kestrel.dev',
      campaignRef: 'inapp-q4-nps',
      comment: 'The MCP tools let our assistant summarize feedback trends in seconds.',
      tags: ['automation', 'mcp'],
      daysAgo: 5,
    },
    {
      survey: 'q4-product-nps',
      score: 9,
      segment: 'self-serve',
      respondent: 'nina@orbitlabs.org',
      campaignRef: 'inapp-q4-nps',
      comment: 'CSV exports match our BI warehouse schema cleanly.',
      tags: ['export', 'reporting'],
      daysAgo: 6,
    },
    {
      survey: 'q4-product-nps',
      score: 8,
      segment: 'smb',
      respondent: 'tom@ridgefield.net',
      campaignRef: 'inapp-q4-nps',
      comment: 'Great product overall; would love scheduled digest reminders.',
      tags: ['reminders', 'roadmap'],
      daysAgo: 8,
    },
    {
      survey: 'q4-product-nps',
      score: 5,
      segment: 'self-serve',
      respondent: 'priya@solaris.app',
      campaignRef: 'inapp-q4-nps',
      comment: 'Filtering verbatim tags took a few clicks to discover.',
      tags: ['ux', 'search'],
      daysAgo: 10,
    },
    {
      survey: 'q4-product-nps',
      score: 4,
      segment: 'enterprise',
      respondent: 'chris@veritas.com',
      campaignRef: 'inapp-q4-nps',
      comment: 'Migration guide from legacy Qualtrics exports needs clearer mapping examples.',
      tags: ['docs', 'migration'],
      daysAgo: 12,
    },

    // CSAT (5 responses: 4 positive, 1 neutral => 80% CSAT)
    {
      survey: 'support-ticket-csat',
      score: 5,
      segment: 'enterprise',
      respondent: 'hannah@acmecloud.io',
      campaignRef: 'post-ticket-digest',
      comment: 'Issue diagnosed in 15 minutes with a clear root-cause summary.',
      tags: ['speed', 'support'],
      daysAgo: 1,
    },
    {
      survey: 'support-ticket-csat',
      score: 5,
      segment: 'smb',
      respondent: 'carlos@pinecrest.co',
      campaignRef: 'post-ticket-digest',
      comment: 'Helpful follow-up notes and proactive check after rollout.',
      tags: ['support', 'communication'],
      daysAgo: 3,
    },
    {
      survey: 'support-ticket-csat',
      score: 4,
      segment: 'enterprise',
      respondent: 'sofia@meridian.org',
      campaignRef: 'post-ticket-digest',
      comment: 'Resolution worked right away; status updates during triage were steady.',
      tags: ['reliability', 'support'],
      daysAgo: 4,
    },
    {
      survey: 'support-ticket-csat',
      score: 4,
      segment: 'smb',
      respondent: 'liam@harbor.dev',
      campaignRef: 'post-ticket-digest',
      comment: 'Good answer, though finding the RBAC snippet took one extra message.',
      tags: ['docs', 'rbac'],
      daysAgo: 7,
    },
    {
      survey: 'support-ticket-csat',
      score: 3,
      segment: 'self-serve',
      respondent: 'zoe@canvas.io',
      campaignRef: 'post-ticket-digest',
      comment: 'Resolved eventually after two timezone handoffs.',
      tags: ['sla', 'response-time'],
      daysAgo: 11,
    },

    // CES (5 responses: 4 positive, 0 neutral, 1 negative => 80% CES)
    {
      survey: 'onboarding-ces',
      score: 7,
      segment: 'self-serve',
      respondent: 'noah@quickship.io',
      comment: 'First survey went live in under three minutes.',
      tags: ['onboarding', 'speed'],
      daysAgo: 2,
    },
    {
      survey: 'onboarding-ces',
      score: 6,
      segment: 'smb',
      respondent: 'ava@fieldwork.co',
      comment: 'Campaign creation flow and target progress tracking were intuitive.',
      tags: ['onboarding', 'ux'],
      daysAgo: 4,
    },
    {
      survey: 'onboarding-ces',
      score: 6,
      segment: 'enterprise',
      respondent: 'omar@atlasbank.com',
      comment: 'Clean light UI with zero clutter during initial team rollout.',
      tags: ['ux', 'onboarding'],
      daysAgo: 6,
    },
    {
      survey: 'onboarding-ces',
      score: 5,
      segment: 'self-serve',
      respondent: 'grace@lumen.dev',
      comment: 'Straightforward once we picked the right segment axis.',
      tags: ['segmentation', 'onboarding'],
      daysAgo: 9,
    },
    {
      survey: 'onboarding-ces',
      score: 2,
      segment: 'enterprise',
      respondent: 'ethan@civicdata.org',
      comment: 'Would prefer bulk CSV import for historical baseline scores.',
      tags: ['import', 'migration'],
      daysAgo: 13,
    },
  ]

  for (const r of responses) {
    await api.recordResponse(r.survey, {
      score: r.score,
      segment: r.segment,
      respondent: r.respondent,
      campaignRef: r.campaignRef,
      comment: r.comment,
      tags: r.tags,
      source: 'console',
      respondedAt: daysAgoISO(r.daysAgo),
    })
  }
}
