// Seed realistic demo policies, employees, adjustments, and leave requests
// (including an intentional department overlap to highlight conflict detection).
import { addDaysISO, newEmployeeBalance, newLeavePolicy } from './addon'
import type { TimeoffAPI } from './api'

function nextMondayISO(baseISO: string): string {
  const d = new Date(`${baseISO}T00:00:00Z`)
  const wd = d.getUTCDay()
  const add = wd === 0 ? 1 : wd === 1 ? 7 : 8 - wd
  return addDaysISO(baseISO, add)
}

export async function seedDemoWorkspace(api: TimeoffAPI): Promise<void> {
  const today = new Date().toISOString().slice(0, 10)
  const mon1 = nextMondayISO(today)
  const year = new Date().getUTCFullYear()

  const policies = [
    newLeavePolicy('us-pto', {
      displayName: 'US Paid Time Off',
      slug: 'us-pto',
      leaveType: 'pto',
      annualAccrualHours: 160,
      carryoverCapHours: 40,
      maxNegativeHours: 16,
      requiresApproval: true,
      minNoticeDays: 0,
      holidays: [`${year}-01-01`, `${year}-07-04`, `${year}-11-26`, `${year}-12-25`],
      active: true,
      notes: 'Standard full-time salaried PTO plan with up to 40h annual carryover.',
    }),
    newLeavePolicy('sick-leave', {
      displayName: 'Paid Sick & Wellness',
      slug: 'sick-leave',
      leaveType: 'sick',
      annualAccrualHours: 80,
      carryoverCapHours: 24,
      maxNegativeHours: 0,
      requiresApproval: false,
      minNoticeDays: 0,
      holidays: [],
      active: true,
      notes: 'Auto-approved wellness and medical leave; no advance notice required.',
    }),
    newLeavePolicy('parental-leave', {
      displayName: 'Parental Leave',
      slug: 'parental-leave',
      leaveType: 'parental',
      annualAccrualHours: 480,
      carryoverCapHours: 0,
      maxNegativeHours: 0,
      requiresApproval: true,
      minNoticeDays: 0,
      holidays: [],
      active: true,
      notes: '12 weeks paid bonding leave for primary and secondary caregivers.',
    }),
  ]

  for (const policy of policies) {
    try {
      await api.createPolicy(policy)
    } catch {
      // ignore if already exists
    }
  }

  const employees = [
    newEmployeeBalance('maya-lin', {
      employeeName: 'Maya Lin',
      employeeEmail: 'maya.lin@acme.io',
      department: 'Engineering',
      managerEmail: 'elena.rodriguez@acme.io',
      policyRef: 'us-pto',
      startingHours: 120,
      accruedHours: 40,
      notes: 'Staff Platform Engineer',
    }),
    newEmployeeBalance('david-okafor', {
      employeeName: 'David Okafor',
      employeeEmail: 'david.okafor@acme.io',
      department: 'Engineering',
      managerEmail: 'elena.rodriguez@acme.io',
      policyRef: 'us-pto',
      startingHours: 96,
      accruedHours: 32,
      notes: 'Senior Backend Engineer',
    }),
    newEmployeeBalance('sofia-alvarez', {
      employeeName: 'Sofia Alvarez',
      employeeEmail: 'sofia.alvarez@acme.io',
      department: 'Design',
      managerEmail: 'marcus.chen@acme.io',
      policyRef: 'us-pto',
      startingHours: 112,
      accruedHours: 40,
      notes: 'Principal Product Designer',
    }),
    newEmployeeBalance('liam-brooks', {
      employeeName: 'Liam Brooks',
      employeeEmail: 'liam.brooks@acme.io',
      department: 'Operations',
      managerEmail: 'marcus.chen@acme.io',
      policyRef: 'sick-leave',
      startingHours: 64,
      accruedHours: 16,
      notes: 'People & Workplace Ops',
    }),
  ]

  for (const emp of employees) {
    try {
      await api.createEmployee(emp)
    } catch {
      // ignore if already exists
    }
  }

  // Record a carryover adjustment for Maya
  try {
    await api.adjustBalance('maya-lin', {
      kind: 'carryover',
      deltaHours: 16,
      note: 'Unused PTO carried over from prior fiscal year',
    })
  } catch {
    // ignore duplicate/transient failures during seed
  }

  // Overlapping Engineering PTO requests (creates a real coverage conflict alert)
  try {
    const r1 = await api.requestLeave('maya-lin', {
      startDate: mon1,
      endDate: addDaysISO(mon1, 4),
      reason: 'Family mountain retreat',
    })
    await api.decideLeave('maya-lin', {
      requestId: r1.request.id,
      decision: 'approve',
      decisionNote: 'Coverage handed off to backup engineer.',
    })
  } catch {
    // ignore if already seeded
  }

  try {
    await api.requestLeave('david-okafor', {
      startDate: addDaysISO(mon1, 2),
      endDate: addDaysISO(mon1, 4),
      reason: 'Out-of-town wedding',
    })
  } catch {
    // ignore if already seeded
  }

  try {
    await api.requestLeave('sofia-alvarez', {
      startDate: addDaysISO(mon1, 7),
      endDate: addDaysISO(mon1, 9),
      reason: 'Spring recharge break',
    })
  } catch {
    // ignore if already seeded
  }

  try {
    await api.requestLeave('liam-brooks', {
      startDate: addDaysISO(mon1, 1),
      endDate: addDaysISO(mon1, 1),
      hours: 4,
      reason: 'Morning dental appointment',
    })
  } catch {
    // ignore if already seeded
  }
}
