// Seeds 3 realistic wholesale CustomerAccounts and 5 Invoices spanning
// draft, issued (current), partially_paid, overdue (45d), and paid states.
import { newCustomerAccount, newInvoice } from './addon'
import type { InvoicingAPI } from './api'

function isoDateOffset(daysFromToday: number): string {
  const d = new Date()
  d.setUTCHours(0, 0, 0, 0)
  d.setUTCDate(d.getUTCDate() + daysFromToday)
  return d.toISOString().slice(0, 10)
}

async function ensureCustomer(api: InvoicingAPI, name: string, spec: Parameters<typeof newCustomerAccount>[0]): Promise<void> {
  try {
    await api.getCustomer(name)
  } catch {
    await api.createCustomer(newCustomerAccount(spec, name))
  }
}

export async function seedDemoWorkspace(api: InvoicingAPI): Promise<{ customers: number; invoices: number }> {
  await ensureCustomer(api, 'northwind-supply', {
    displayName: 'Northwind Industrial Supply',
    billingEmail: 'ap@northwind-supply.example',
    companyAddress: '410 Harbor Boulevard, Suite 300\nSeattle, WA 98104',
    taxId: 'EIN 91-4820193',
    paymentTermsDays: 30,
    currency: 'USD',
    notes: 'Preferred freight carrier: Cascade Logistics. Net 30 ACH.',
  })
  await ensureCustomer(api, 'blue-harbor-foods', {
    displayName: 'Blue Harbor Foods Co.',
    billingEmail: 'invoices@blueharbor.example',
    companyAddress: '88 Pier Avenue\nPortland, ME 04101',
    taxId: 'EIN 01-7734092',
    paymentTermsDays: 15,
    currency: 'USD',
    notes: 'Monthly cold-chain replenishment contract.',
  })
  await ensureCustomer(api, 'meridian-builders', {
    displayName: 'Meridian Commercial Builders',
    billingEmail: 'accounts@meridianbuilders.example',
    companyAddress: '1200 Congress Ave, Floor 9\nAustin, TX 78701',
    taxId: 'EIN 74-2091844',
    paymentTermsDays: 45,
    currency: 'USD',
    notes: 'Job-site PO number required on all invoices.',
  })

  const remittance = 'ACH Routing: 021000021 · Account: 00048291044 · Reference invoice number on remittance.'

  const existing = await api.listInvoices()
  const names = new Set(existing.map(i => i.metadata.name))
  let created = 0

  // 1. Paid invoice
  if (!names.has('inv-2026-0101')) {
    await api.createInvoice(newInvoice({
      invoiceNumber: 'INV-2026-0101',
      customerRef: 'northwind-supply',
      currency: 'USD',
      taxRateBps: 825,
      issuedAt: isoDateOffset(-60),
      dueAt: isoDateOffset(-30),
      notes: 'Thank you for your prompt settlement.',
      paymentInstructions: remittance,
    }, 'inv-2026-0101'))
    await api.addLine('inv-2026-0101', { description: 'Galvanized steel fasteners (pallet)', quantity: 4, unitPriceCents: 125000 })
    await api.addLine('inv-2026-0101', { description: 'Regional LTL freight delivery', quantity: 1, unitPriceCents: 42000 })
    const issued = await api.issue('inv-2026-0101', { issuedAt: isoDateOffset(-60), dueAt: isoDateOffset(-30) })
    await api.recordPayment('inv-2026-0101', {
      amountCents: issued.totals.totalCents,
      method: 'ach',
      reference: 'ACH-2026-88410',
      note: 'Full invoice settlement',
      paidAt: isoDateOffset(-18),
    })
    created++
  }

  // 2. Overdue invoice (45 days past due -> 31-60d bucket)
  if (!names.has('inv-2026-0102')) {
    await api.createInvoice(newInvoice({
      invoiceNumber: 'INV-2026-0102',
      customerRef: 'blue-harbor-foods',
      currency: 'USD',
      taxRateBps: 550,
      issuedAt: isoDateOffset(-60),
      dueAt: isoDateOffset(-45),
      notes: 'PO #BH-4490 — Insulated shipping containers.',
      paymentInstructions: remittance,
    }, 'inv-2026-0102'))
    await api.addLine('inv-2026-0102', { description: 'Insulated cold-chain totes (pack of 12)', quantity: 6, unitPriceCents: 84000 })
    await api.addLine('inv-2026-0102', { description: 'Food-grade gel refrigerant bricks', quantity: 20, unitPriceCents: 3800 })
    await api.issue('inv-2026-0102', { issuedAt: isoDateOffset(-60), dueAt: isoDateOffset(-45) })
    created++
  }

  // 3. Partially paid invoice (14 days past due -> 1-30d bucket)
  if (!names.has('inv-2026-0103')) {
    await api.createInvoice(newInvoice({
      invoiceNumber: 'INV-2026-0103',
      customerRef: 'meridian-builders',
      currency: 'USD',
      taxRateBps: 825,
      issuedAt: isoDateOffset(-59),
      dueAt: isoDateOffset(-14),
      notes: 'Job Site: Congress Tower Annex — Phase 2.',
      paymentInstructions: remittance,
    }, 'inv-2026-0103'))
    await api.addLine('inv-2026-0103', { description: 'Commercial LED high-bay fixtures', quantity: 18, unitPriceCents: 31500 })
    await api.addLine('inv-2026-0103', { description: 'Emergency battery backup modules', quantity: 6, unitPriceCents: 22500 })
    await api.addLine('inv-2026-0103', { description: 'Lift-gate delivery & staging', quantity: 1, unitPriceCents: 55000 })
    await api.issue('inv-2026-0103', { issuedAt: isoDateOffset(-59), dueAt: isoDateOffset(-14) })
    await api.recordPayment('inv-2026-0103', {
      amountCents: 350000,
      method: 'wire',
      reference: 'WIRE-90421-MCB',
      note: 'Initial 50% mobilization payment',
      paidAt: isoDateOffset(-9),
    })
    created++
  }

  // 4. Issued current invoice (due in 21 days)
  if (!names.has('inv-2026-0104')) {
    await api.createInvoice(newInvoice({
      invoiceNumber: 'INV-2026-0104',
      customerRef: 'northwind-supply',
      currency: 'USD',
      taxRateBps: 825,
      issuedAt: isoDateOffset(-9),
      dueAt: isoDateOffset(21),
      notes: 'Q2 scheduled restock order #NW-712.',
      paymentInstructions: remittance,
    }, 'inv-2026-0104'))
    await api.addLine('inv-2026-0104', { description: 'Heavy-duty pallet racking beams (set of 8)', quantity: 5, unitPriceCents: 98000 })
    await api.addLine('inv-2026-0104', { description: 'Safety lock pins & anchor kit', quantity: 10, unitPriceCents: 4500 })
    await api.issue('inv-2026-0104', { issuedAt: isoDateOffset(-9), dueAt: isoDateOffset(21) })
    created++
  }

  // 5. Draft invoice ready for editing & issuing
  if (!names.has('inv-2026-0105')) {
    await api.createInvoice(newInvoice({
      invoiceNumber: 'INV-2026-0105',
      customerRef: 'blue-harbor-foods',
      currency: 'USD',
      taxRateBps: 550,
      notes: 'Pending final pallet count verification prior to issue.',
      paymentInstructions: remittance,
    }, 'inv-2026-0105'))
    await api.addLine('inv-2026-0105', { description: 'Vacuum-sealed liner rolls (case)', quantity: 8, unitPriceCents: 16250 })
    await api.addLine('inv-2026-0105', { description: 'Thermal shipping labels (roll of 1000)', quantity: 12, unitPriceCents: 2950 })
    created++
  }

  return { customers: 3, invoices: created }
}
