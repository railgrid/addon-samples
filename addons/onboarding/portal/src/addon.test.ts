import { describe, expect, it } from 'vitest'
import {
  buildDuplicatePlan,
  buildJourneyChecklistMarkdown,
  buildWeeklyLaunchDigestMarkdown,
  computeJourneyTimeline,
  computeOwnerBottlenecks,
  elementTag,
  exportPlaybookJSON,
  formatBpsPercent,
  formatShortDate,
  incompleteTasksInPhase,
  parseAndValidatePlaybookImport,
  pluralize,
  slugify,
  type JourneyDetailData,
  type MaterializedTask,
  type OnboardingPlan,
  type OverviewData,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses console attribute when present, otherwise railgrid-addon-onboarding', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-custom-123' }))).toBe('railgrid-addon-custom-123')
    expect(elementTag(null)).toBe('railgrid-addon-onboarding')
  })
})

describe('formatting helpers', () => {
  it('formats basis points cleanly without floats drifting', () => {
    expect(formatBpsPercent(0)).toBe('0%')
    expect(formatBpsPercent(6250)).toBe('62.5%')
    expect(formatBpsPercent(10000)).toBe('100%')
  })

  it('formats dates cleanly as short dates', () => {
    expect(formatShortDate('2026-03-07')).toBe('Mar 7, 2026')
    expect(formatShortDate('2026-12-25T14:30:00Z')).toBe('Dec 25, 2026')
    expect(formatShortDate(undefined)).toBe('—')
  })

  it('pluralizes cleanly without (s) copy', () => {
    expect(pluralize(1, 'task')).toBe('1 task')
    expect(pluralize(3, 'task')).toBe('3 tasks')
    expect(pluralize(0, 'day')).toBe('0 days')
  })

  it('slugifies titles safely', () => {
    expect(slugify('Engineering New Hire (2026)')).toBe('engineering-new-hire-2026')
  })

  it('duplicates playbooks with collision-free slugs and cloned tasks', () => {
    const source: OnboardingPlan = {
      metadata: { name: 'eng-hire' },
      spec: {
        displayName: 'Engineering Hire',
        kind: 'employee',
        durationDays: 90,
        active: true,
        tasks: [{ id: 't1', title: 'Setup sandbox', phase: 'day_1', ownerRole: 'Buddy', dayOffset: 0, required: true, actionHint: 'provision_sandbox' }],
      },
    }
    const copy1 = buildDuplicatePlan(source, ['eng-hire'])
    expect(copy1.metadata.name).toBe('eng-hire-copy')
    expect(copy1.spec?.displayName).toBe('Engineering Hire (Copy)')
    expect(copy1.spec?.tasks?.[0].actionHint).toBe('provision_sandbox')

    const copy2 = buildDuplicatePlan(source, ['eng-hire', 'eng-hire-copy'])
    expect(copy2.metadata.name).toBe('eng-hire-copy-2')
  })

  it('filters incomplete phase tasks and renders checklist markdown', () => {
    const detail: JourneyDetailData = {
      today: '2026-12-29',
      health: 'at_risk',
      journey: {
        metadata: { name: 'maya-eng' },
        spec: { subjectName: 'Maya Patel', kind: 'employee', planRef: 'eng-hire', startDate: '2026-12-20', targetDate: '2027-03-20', managerEmail: 'elena@acme.dev' },
      },
      plan: null,
      metrics: { totalTasks: 2, completedTasks: 1, skippedTasks: 0, pendingTasks: 1, inProgressTasks: 0, overdueTasks: 0, dueWithin7Days: 1, requiredRemaining: 1, progressBps: 5000, onTimeDoneCount: 1, doneCount: 1, onTimeBps: 10000 },
      phases: [
        {
          phase: 'day_1',
          label: 'Day 1',
          totalTasks: 2,
          completedTasks: 1,
          skippedTasks: 0,
          overdueTasks: 0,
          progressBps: 5000,
          tasks: [
            { id: '1', journeyUid: 'u', journeyName: 'maya-eng', planName: 'eng-hire', sortOrder: 0, taskKey: 't1', title: 'Sign handbook', phase: 'day_1', ownerRole: 'New Hire', dueDate: '2026-12-20', required: true, status: 'completed', daysOverdue: 0, isOverdue: false },
            { id: '2', journeyUid: 'u', journeyName: 'maya-eng', planName: 'eng-hire', sortOrder: 1, taskKey: 't2', title: 'Verify SSO', phase: 'day_1', ownerRole: 'Buddy', dueDate: '2026-12-21', required: true, status: 'pending', daysOverdue: 0, isOverdue: false },
          ],
        },
      ],
      tasks: [],
    }
    expect(incompleteTasksInPhase(detail.phases[0]).map(t => t.taskKey)).toEqual(['t2'])
    const md = buildJourneyChecklistMarkdown(detail)
    expect(md).toContain('# 30-60-90 Day Plan: Maya Patel')
    expect(md).toContain('- [x] **Sign handbook** *(Required)*')
    expect(md).toContain('- [ ] **Verify SSO** *(Required)*')
  })

  it('ranks owner bottlenecks by required overdue, count, and max days late', () => {
    const base: Omit<MaterializedTask, 'id' | 'journeyName' | 'assigneeEmail' | 'ownerRole' | 'required' | 'daysOverdue' | 'isOverdue' | 'status'> = {
      journeyUid: 'u',
      planName: 'p',
      sortOrder: 0,
      taskKey: 'k',
      title: 'Task',
      phase: 'week_1',
      dueDate: '2026-12-20',
    }
    const list: MaterializedTask[] = [
      { ...base, id: '1', journeyName: 'acme', assigneeEmail: 'ops@acme.dev', ownerRole: 'IT', required: false, daysOverdue: 4, isOverdue: true, status: 'pending' },
      { ...base, id: '2', journeyName: 'northstar', assigneeEmail: 'ops@acme.dev', ownerRole: 'IT', required: false, daysOverdue: 6, isOverdue: true, status: 'in_progress' },
      { ...base, id: '3', journeyName: 'meridian', assigneeEmail: 'csm@acme.dev', ownerRole: 'Manager', required: true, daysOverdue: 3, isOverdue: true, status: 'pending' },
      { ...base, id: '4', journeyName: 'meridian', assigneeEmail: '', ownerRole: 'Customer', required: false, daysOverdue: 2, isOverdue: true, status: 'pending' },
      { ...base, id: '5', journeyName: 'done-j', assigneeEmail: 'ops@acme.dev', ownerRole: 'IT', required: true, daysOverdue: 9, isOverdue: true, status: 'completed' },
    ]
    const ranked = computeOwnerBottlenecks(list, 5)
    expect(ranked[0].owner).toBe('csm@acme.dev')
    expect(ranked[0].requiredOverdueCount).toBe(1)
    expect(ranked[1].owner).toBe('ops@acme.dev')
    expect(ranked[1].overdueCount).toBe(2)
    expect(ranked[1].maxDaysOverdue).toBe(6)
    expect(ranked[1].journeyNames).toEqual(['acme', 'northstar'])
    expect(ranked[2].owner).toBe('Customer')
  })

  it('computes journey timeline progress with Day 30 marker and status phases', () => {
    const mid = computeJourneyTimeline('2026-12-01', '2027-03-01', '2026-12-31', 'active')
    expect(mid).not.toBeNull()
    expect(mid?.phase).toBe('in_progress')
    expect(mid?.totalDays).toBe(90)
    expect(mid?.elapsedDays).toBe(30)
    expect(mid?.elapsedPct).toBe(33)
    expect(mid?.day30Pct).toBe(33)
    expect(mid?.label).toBe('Day 30 of 90 · 60 days remaining')

    const upcoming = computeJourneyTimeline('2027-01-10', '2027-02-09', '2027-01-05', 'planned')
    expect(upcoming?.phase).toBe('upcoming')
    expect(upcoming?.elapsedPct).toBe(0)
    expect(upcoming?.day30Pct).toBeNull()
    expect(upcoming?.label).toBe('Starts in 5 days')

    const late = computeJourneyTimeline('2026-11-01', '2026-12-01', '2026-12-06', 'active')
    expect(late?.phase).toBe('past_target')
    expect(late?.elapsedPct).toBe(100)
    expect(late?.label).toBe('5 days past target')

    const done = computeJourneyTimeline('2026-11-01', '2026-12-01', '2026-12-06', 'completed')
    expect(done?.phase).toBe('completed')
  })

  it('builds executive weekly launch digest markdown', () => {
    const overview: OverviewData = {
      today: '2026-12-29',
      kpis: {
        totalJourneys: 3,
        activeJourneys: 2,
        completedJourneys: 1,
        completionRateBps: 5500,
        cohortCompletionRateBps: 3333,
        onTrackCount: 2,
        atRiskCount: 0,
        blockedCount: 1,
        onTimeBps: 8000,
        overdueTasks: 1,
        dueWithin7Days: 2,
        activePlans: 2,
        totalPlans: 2,
        avgCompletionDays: 18,
      },
      kindBreakdown: [],
      phaseBreakdown: [
        { phase: 'day_1', label: 'Day 1', totalTasks: 4, completedTasks: 3, skippedTasks: 0, pendingTasks: 1, overdueTasks: 1, progressBps: 7500 },
      ],
      activeJourneys: [
        {
          name: 'meridian',
          planRef: 'enterprise',
          subjectName: 'Meridian Health',
          kind: 'customer',
          startDate: '2026-12-10',
          state: 'active',
          health: 'blocked',
          totalTasks: 5,
          completedTasks: 1,
          skippedTasks: 0,
          pendingTasks: 4,
          overdueTasks: 1,
          dueWithin7Days: 1,
          requiredRemaining: 3,
          progressBps: 2000,
        },
        {
          name: 'acme',
          planRef: 'enterprise',
          subjectName: 'Acme Cloud',
          kind: 'customer',
          startDate: '2026-12-20',
          state: 'active',
          health: 'on_track',
          totalTasks: 5,
          completedTasks: 4,
          skippedTasks: 0,
          pendingTasks: 1,
          overdueTasks: 0,
          dueWithin7Days: 1,
          requiredRemaining: 1,
          progressBps: 8000,
        },
      ],
      overdueRadar: [
        { id: 't1', journeyUid: 'u1', journeyName: 'meridian', planName: 'enterprise', sortOrder: 0, taskKey: 'sso', title: 'Configure SSO', phase: 'day_1', ownerRole: 'Manager', assigneeEmail: 'elena@acme.dev', dueDate: '2026-12-20', required: true, status: 'pending', daysOverdue: 9, isOverdue: true },
      ],
    }

    const md = buildWeeklyLaunchDigestMarkdown(overview)
    expect(md).toContain('# Weekly Onboarding Launch Digest — 2026-12-29')
    expect(md).toContain('| Avg Task Completion | 55% |')
    expect(md).toContain('Meridian Health')
    expect(md).toContain('elena@acme.dev')
    expect(md).toContain('Acme Cloud')
    expect(md).toContain('| Day 1 | 3/4 | 75% | 1 |')
  })

  it('exports portable playbook JSON and strictly validates imports', () => {
    const plan: OnboardingPlan = {
      metadata: { name: 'partner-launch', uid: 'should-be-omitted' },
      spec: {
        displayName: 'Partner Reseller Launch',
        kind: 'partner',
        department: 'Alliances',
        durationDays: 45,
        active: true,
        tasks: [
          { id: 'enablement', title: 'Enable partner portal', phase: 'week_1', ownerRole: 'Manager', dayOffset: 3, required: true, linkUrl: 'https://docs.acme.dev/partner', actionHint: 'worksuite_doc' },
        ],
      },
    }
    const raw = exportPlaybookJSON(plan)
    expect(raw).not.toContain('should-be-omitted')

    const ok = parseAndValidatePlaybookImport(raw, ['partner-launch'])
    expect(ok.ok).toBe(true)
    if (ok.ok) {
      expect(ok.plan.metadata.name).toBe('partner-launch-2')
      expect(ok.plan.spec?.kind).toBe('partner')
      expect(ok.plan.spec?.tasks?.[0].actionHint).toBe('worksuite_doc')
    }

    expect(parseAndValidatePlaybookImport('{bad json').ok).toBe(false)
    expect(parseAndValidatePlaybookImport('[]').ok).toBe(false)

    const invalid = parseAndValidatePlaybookImport(JSON.stringify({
      spec: {
        displayName: '',
        kind: 'alien',
        durationDays: 999,
        tasks: [{ title: '', phase: 'bogus', dayOffset: 500, linkUrl: 'javascript:alert(1)', actionHint: 'delete_everything' }],
      },
    }))
    expect(invalid.ok).toBe(false)
    if (!invalid.ok) {
      expect(invalid.errors.length).toBeGreaterThanOrEqual(6)
    }
  })
})
