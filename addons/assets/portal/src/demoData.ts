// Idempotent demo workspace seeder for addon-assets.
// Creates realistic AssetCategories, Assets, seat checkouts, and maintenance
// logs via the real Kubernetes API and verb endpoints (skipping items that exist).
import { GROUP, VERSION, type Asset, type AssetCategory } from './addon'
import type { AssetsAPI, CheckoutPayload, LogMaintenancePayload } from './api'

function isoDaysFromNow(days: number): string {
  const dt = new Date()
  dt.setUTCDate(dt.getUTCDate() + days)
  return dt.toISOString().slice(0, 10)
}

function isoMonthsAgo(months: number): string {
  const dt = new Date()
  dt.setUTCMonth(dt.getUTCMonth() - months)
  return dt.toISOString().slice(0, 10)
}

export interface SeedResult {
  categoriesCreated: number
  assetsCreated: number
  checkoutsCreated: number
  maintenanceCreated: number
}

function alreadyExists(err: unknown): boolean {
  const msg = err instanceof Error ? err.message : String(err)
  return /already exists/i.test(msg)
}

export async function seedDemoWorkspace(api: AssetsAPI): Promise<SeedResult> {
  const result: SeedResult = {
    categoriesCreated: 0,
    assetsCreated: 0,
    checkoutsCreated: 0,
    maintenanceCreated: 0,
  }

  const categories: AssetCategory[] = [
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'AssetCategory',
      metadata: { name: 'laptops' },
      spec: { displayName: 'Engineering Laptops', kind: 'hardware', depreciationMonths: 36, maintenanceIntervalDays: 365, notes: 'Standard 36-month straight-line schedule.' },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'AssetCategory',
      metadata: { name: 'saas-dev' },
      spec: { displayName: 'Developer SaaS', kind: 'saas_license', depreciationMonths: 0, maintenanceIntervalDays: 90, notes: 'Quarterly seat true-up and offboarding audit.' },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'AssetCategory',
      metadata: { name: 'cloud-edge' },
      spec: { displayName: 'Cloud & Edge Nodes', kind: 'cloud_device', depreciationMonths: 48, maintenanceIntervalDays: 180, notes: 'Lab servers, switches, and rack appliances.' },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'AssetCategory',
      metadata: { name: 'peripherals' },
      spec: { displayName: 'Displays & Peripherals', kind: 'peripheral', depreciationMonths: 60, maintenanceIntervalDays: 0, notes: 'Studio displays, docks, and security keys.' },
    },
  ]

  for (const cat of categories) {
    try {
      await api.createCategory(cat)
      result.categoriesCreated++
    } catch (e) {
      if (!alreadyExists(e)) throw e
    }
  }

  const assets: Array<{
    obj: Asset
    checkouts?: CheckoutPayload[]
    maintenance?: LogMaintenancePayload[]
  }> = [
    {
      obj: {
        apiVersion: `${GROUP}/${VERSION}`,
        kind: 'Asset',
        metadata: { name: 'mbp-16-m4-01' },
        spec: {
          assetTag: 'AST-2026-0001',
          displayName: 'MacBook Pro 16" M4 Max',
          categoryRef: 'laptops',
          assetType: 'hardware',
          state: 'in_stock',
          serialNumber: 'C02YM4X9Q1',
          vendor: 'Apple',
          location: 'SF HQ · Floor 4',
          purchaseDate: isoMonthsAgo(12),
          warrantyExpiresAt: isoDaysFromNow(18),
          purchasePriceCents: 399900,
          totalSeats: 1,
          notes: '64GB RAM / 2TB SSD developer workstation.',
        },
      },
      checkouts: [
        { assigneeName: 'Maya Lin', assigneeEmail: 'maya.lin@acme.dev', department: 'Platform', seatCount: 1, note: 'Primary engineering laptop' },
      ],
      maintenance: [
        { kind: 'inspection', summary: 'AppleCare+ battery & thermal diagnostics passed', costCents: 0, performedBy: 'IT Ops', nextDueAt: isoDaysFromNow(180) },
      ],
    },
    {
      obj: {
        apiVersion: `${GROUP}/${VERSION}`,
        kind: 'Asset',
        metadata: { name: 'thinkpad-x1-02' },
        spec: {
          assetTag: 'AST-2026-0002',
          displayName: 'ThinkPad X1 Carbon Gen 12',
          categoryRef: 'laptops',
          assetType: 'hardware',
          state: 'in_stock',
          serialNumber: 'PF4X1C0029',
          vendor: 'Lenovo',
          location: 'Austin Stockroom',
          purchaseDate: isoMonthsAgo(6),
          warrantyExpiresAt: isoDaysFromNow(540),
          purchasePriceCents: 229900,
          totalSeats: 1,
          notes: 'Spare Linux workstation imaged with Fedora.',
        },
      },
    },
    {
      obj: {
        apiVersion: `${GROUP}/${VERSION}`,
        kind: 'Asset',
        metadata: { name: 'mac-mini-build-03' },
        spec: {
          assetTag: 'AST-2026-0003',
          displayName: 'Mac mini M4 Pro CI Runner',
          categoryRef: 'cloud-edge',
          assetType: 'cloud_device',
          state: 'maintenance',
          serialNumber: 'H2QCI0088',
          vendor: 'Apple',
          location: 'US-West Lab Rack 2',
          purchaseDate: isoMonthsAgo(20),
          warrantyExpiresAt: isoDaysFromNow(-7),
          purchasePriceCents: 199900,
          totalSeats: 1,
          notes: 'Queued for NVMe enclosure replacement.',
        },
      },
      maintenance: [
        { kind: 'repair', summary: 'Replaced failing Thunderbolt dock & updated firmware', costCents: 28500, performedBy: 'Site Reliability', setState: 'maintenance' },
      ],
    },
    {
      obj: {
        apiVersion: `${GROUP}/${VERSION}`,
        kind: 'Asset',
        metadata: { name: 'github-enterprise' },
        spec: {
          assetTag: 'LIC-2026-0101',
          displayName: 'GitHub Enterprise Cloud',
          categoryRef: 'saas-dev',
          assetType: 'saas_license',
          state: 'in_stock',
          serialNumber: 'GHE-CTR-9921',
          vendor: 'GitHub',
          location: 'Global SSO',
          purchaseDate: isoMonthsAgo(10),
          warrantyExpiresAt: isoDaysFromNow(25),
          monthlyCostCents: 105000,
          totalSeats: 50,
          notes: 'Includes Actions runner minutes and GHAS add-on.',
        },
      },
      checkouts: [
        { assigneeName: 'Core Platform Team', assigneeEmail: 'platform@acme.dev', department: 'Engineering', seatCount: 18, note: 'Annual org allocation' },
        { assigneeName: 'Product Engineering', assigneeEmail: 'product-eng@acme.dev', department: 'Engineering', seatCount: 24, note: 'Frontend & API squads' },
        { assigneeName: 'Security Guild', assigneeEmail: 'security@acme.dev', department: 'Security', seatCount: 3, note: 'Audit & advisory reviewers' },
      ],
      maintenance: [
        { kind: 'renewal', summary: 'Q4 true-up completed; 5 seats buffered for hires', costCents: 105000, performedBy: 'Procurement', nextDueAt: isoDaysFromNow(25) },
      ],
    },
    {
      obj: {
        apiVersion: `${GROUP}/${VERSION}`,
        kind: 'Asset',
        metadata: { name: 'figma-org' },
        spec: {
          assetTag: 'LIC-2026-0102',
          displayName: 'Figma Organization',
          categoryRef: 'saas-dev',
          assetType: 'saas_license',
          state: 'in_stock',
          serialNumber: 'FIG-ORG-4412',
          vendor: 'Figma',
          location: 'Global SSO',
          purchaseDate: isoMonthsAgo(8),
          warrantyExpiresAt: isoDaysFromNow(120),
          monthlyCostCents: 90000,
          totalSeats: 20,
          notes: 'Full editor seats pooled across Design and PM.',
        },
      },
      checkouts: [
        { assigneeName: 'Product Design', assigneeEmail: 'design@acme.dev', department: 'Design', seatCount: 6, note: 'Active design leads' },
      ],
    },
    {
      obj: {
        apiVersion: `${GROUP}/${VERSION}`,
        kind: 'Asset',
        metadata: { name: 'studio-display-01' },
        spec: {
          assetTag: 'AST-2026-0014',
          displayName: 'Apple Studio Display 27"',
          categoryRef: 'peripherals',
          assetType: 'peripheral',
          state: 'in_stock',
          serialNumber: 'C02SD2711A',
          vendor: 'Apple',
          location: 'SF HQ · Desk 4B',
          purchaseDate: isoMonthsAgo(18),
          warrantyExpiresAt: isoDaysFromNow(310),
          purchasePriceCents: 159900,
          totalSeats: 1,
          notes: 'Standard glass, tilt-adjustable stand.',
        },
      },
      checkouts: [
        { assigneeName: 'David Okafor', assigneeEmail: 'david@acme.dev', department: 'Design', seatCount: 1, note: 'Desk 4B kit' },
      ],
    },
  ]

  for (const item of assets) {
    const name = item.obj.metadata.name!
    let created = false
    try {
      await api.createAsset(item.obj)
      result.assetsCreated++
      created = true
    } catch (e) {
      if (!alreadyExists(e)) throw e
    }
    if (created && item.checkouts) {
      for (const co of item.checkouts) {
        try {
          await api.checkout(name, co)
          result.checkoutsCreated++
        } catch {
          // Ignore if already checked out on race/retry.
        }
      }
    }
    if (created && item.maintenance) {
      for (const mnt of item.maintenance) {
        try {
          await api.logMaintenance(name, mnt)
          result.maintenanceCreated++
        } catch {
          // Ignore transient retry issues.
        }
      }
    }
  }

  return result
}
