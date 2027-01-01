<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTableDeleteButton from '@portal/portalkit/ResourceTableDeleteButton.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { ArrowRight, MessageSquare, Plus, Search, Sparkles } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import {
  connectionStatus,
  effectiveMaxRefundCents,
  effectiveMode,
  formatCents,
  newMockConnection,
  statusTone,
  type CustomerLookupResult,
  type StripeCharge,
  type StripeConnection,
} from '../addon'
import { errorMessage, type StripeOpsAPI } from '../api'
import { canAskAssistant, type StripeOpsContext } from '../context'
import { routePath } from '../routes'
import { askToDeleteConnection, removeConnection } from './remove'

const props = defineProps<{
  api: StripeOpsAPI
  ctx: StripeOpsContext
  selected?: string
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { items: connections, synced, error } = useWatchedCollection<StripeConnection>(
  () => ({ fetch: props.ctx.fetch, target: props.api.connections.watchTarget() }),
)

const creatingDemo = ref(false)
const deleting = ref<Record<string, boolean>>({})
const pageError = ref('')

const lookupConnName = ref(props.selected ?? '')
const lookupQuery = ref('')
const lookupLoading = ref(false)
const lookupError = ref('')
const lookupResult = ref<CustomerLookupResult | null>(null)

watch(
  connections,
  list => {
    if (!lookupConnName.value && list.length > 0) {
      lookupConnName.value = list[0].metadata.name
    }
  },
  { immediate: true },
)

const connectionOptions = computed<FormSelectOption[]>(() =>
  connections.value.map(c => ({
    value: c.metadata.name,
    label: `${c.spec?.displayName || c.metadata.name} (${effectiveMode(c)})`,
  })),
)

const columns = [
  { key: 'name', label: 'Connection', primary: true },
  { key: 'displayName', label: 'Display Name' },
  { key: 'mode', label: 'Mode' },
  { key: 'account', label: 'Account' },
  { key: 'cap', label: 'Max Refund' },
  { key: 'status', label: 'Status' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]

const rows = computed(() =>
  connections.value.map(conn => ({
    name: conn.metadata.name,
    uid: conn.metadata.uid,
    displayName: conn.spec?.displayName ?? '',
    mode: effectiveMode(conn),
    account: conn.status?.accountName || '—',
    cap: formatCents(effectiveMaxRefundCents(conn), conn.status?.currency || 'usd'),
    status: connectionStatus(conn),
    actions: '',
  })),
)

const showAsk = computed(() => canAskAssistant(props.ctx))

function askAssistant() {
  const conn = lookupConnName.value || 'demo-stripe'
  props.ctx.askAssistant?.(
    `Use StripeConnection "${conn}" to look up customers with recent or duplicate charges (e.g. initech@example.com), explain their subscription status, and draft a PendingApproval refund request if warranted.`,
  )
}

async function createDemoConnection() {
  pageError.value = ''
  creatingDemo.value = true
  try {
    await props.api.connections.create(newMockConnection('demo-stripe'))
    lookupConnName.value = 'demo-stripe'
    toast('ok', 'Created demo mock connection "demo-stripe".')
  } catch (e) {
    if (isKubeAlreadyExists(e)) {
      lookupConnName.value = 'demo-stripe'
      toast('info', 'Demo connection "demo-stripe" already exists.')
    } else {
      pageError.value = errorMessage(e)
    }
  } finally {
    creatingDemo.value = false
  }
}

async function removeRow(row: Record<string, unknown>) {
  const name = String(row.name)
  if (!(await askToDeleteConnection(name))) return
  pageError.value = ''
  deleting.value = { ...deleting.value, [name]: true }
  try {
    await removeConnection(props.api, name, row.uid ? String(row.uid) : undefined)
    if (lookupConnName.value === name) {
      lookupConnName.value = ''
      lookupResult.value = null
    }
  } catch (e) {
    pageError.value = errorMessage(e)
  } finally {
    const next = { ...deleting.value }
    delete next[name]
    deleting.value = next
  }
}

async function runLookup() {
  if (!lookupConnName.value) {
    lookupError.value = 'Select or create a StripeConnection first.'
    return
  }
  lookupError.value = ''
  lookupLoading.value = true
  try {
    lookupResult.value = await props.api.connections.lookupCustomer(lookupConnName.value, lookupQuery.value.trim())
  } catch (e) {
    lookupError.value = errorMessage(e)
  } finally {
    lookupLoading.value = false
  }
}

function draftRefundPath(charge: StripeCharge): string {
  const refundable = Math.max(charge.amountCents - charge.amountRefunded, 0) || charge.amountCents
  return routePath({
    page: 'refund-create',
    prefill: {
      connectionRef: lookupConnName.value,
      chargeID: charge.id,
      customerEmail: charge.customerEmail,
      amountCents: String(refundable),
    },
  })
}

function subscriptionsFor(customerID: string) {
  return (lookupResult.value?.subscriptions ?? []).filter(s => s.customerID === customerID)
}

function chargesFor(customerID: string) {
  return (lookupResult.value?.charges ?? []).filter(c => c.customerID === customerID)
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Connections & Lookup"
    subtitle="Configure mock or live Stripe connections and inspect customer subscriptions and charges before drafting a refund."
    :loaded="synced"
    :error="error || null"
    :stale="synced && !!error"
  >
    <template #actions>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" @click="askAssistant">
        <MessageSquare :size="14" aria-hidden="true" /> Ask the assistant
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="creatingDemo" @click="createDemoConnection">
        <Sparkles :size="14" aria-hidden="true" />
        {{ creatingDemo ? 'Creating…' : 'Create Demo Mock Connection' }}
      </button>
      <a class="k-btn k-btn--primary" :href="href('connections/new')" @click="go('connections/new', $event)">
        <Plus :size="14" aria-hidden="true" /> New connection
      </a>
    </template>

    <div class="so-sections">
      <InlineNotification
        v-if="pageError"
        tone="error"
        :message="pageError"
        dismissible
        @dismiss="pageError = ''"
      />

      <ResourceSectionCard
        title="Stripe connections"
        description="mode: mock serves 5 deterministic SaaS demo customers with zero Stripe credentials."
      >
        <ResourceTable
          :columns="columns"
          :rows="rows"
          variant="simple"
          aria-label="Stripe connections"
          row-key="name"
          :loaded="synced"
          empty-text="No connections yet. Click 'Create Demo Mock Connection' to start exploring immediately."
          @row-click="(row) => { lookupConnName = String(row.name) }"
        >
          <template #name="{ value }">
            <button class="k-btn k-btn--ghost k-table-resource-link" type="button" @click.stop="lookupConnName = String(value)">
              {{ value }}
            </button>
          </template>
          <template #mode="{ value }">
            <span class="k-badge">{{ value }}</span>
          </template>
          <template #status="{ row }">
            <StatusBadge :status="String(row.status)" :tone="statusTone(String(row.status))" />
          </template>
          <template #actions="{ row }">
            <div class="so-row-actions">
              <ResourceTableDeleteButton
                :label="`Delete connection ${String(row.name)}`"
                :busy-label="`Deleting connection ${String(row.name)}…`"
                :busy="!!deleting[String(row.name)]"
                :disabled="!!deleting[String(row.name)]"
                @click="removeRow(row)"
              />
            </div>
          </template>
        </ResourceTable>
      </ResourceSectionCard>

      <ResourceSectionCard
        title="Customer billing lookup"
        description="Search by email or customer ID (leave blank in mock mode to browse all 5 demo customers)."
      >
        <form class="so-lookup-bar" @submit.prevent="runLookup">
          <div class="so-field">
            <label class="so-field-label" for="lookup-conn">Connection</label>
            <FormSelect
              id="lookup-conn"
              v-model="lookupConnName"
              :options="connectionOptions"
              placeholder="Select a connection"
              :disabled="connectionOptions.length === 0"
            />
          </div>

          <label class="so-field" for="lookup-query">
            <span class="so-field-label">Email, customer ID, or name</span>
            <input
              id="lookup-query"
              v-model="lookupQuery"
              class="k-input"
              placeholder="initech@example.com or cus_mock_acme"
              autocomplete="off"
            />
          </label>

          <button class="k-btn k-btn--primary" type="submit" :disabled="lookupLoading || !lookupConnName">
            <Search :size="14" aria-hidden="true" />
            {{ lookupLoading ? 'Searching…' : 'Lookup customer' }}
          </button>
        </form>

        <InlineNotification
          v-if="lookupError"
          tone="error"
          :message="lookupError"
          style="margin-top: 12px;"
        />

        <div v-if="lookupResult" class="so-customer-list" style="margin-top: 16px;">
          <div class="so-approval-card__meta">
            <span class="k-badge">{{ lookupResult.mode }}</span>
            <span>{{ lookupResult.accountName }}</span>
            <span>{{ lookupResult.customers.length }} customer(s) matched</span>
          </div>

          <p v-if="lookupResult.customers.length === 0" class="so-field-hint">
            No matching customers found for "{{ lookupResult.query }}".
          </p>

          <article v-for="cust in lookupResult.customers" :key="cust.id" class="so-customer-card">
            <div class="so-customer-head">
              <div>
                <span class="so-customer-name">{{ cust.name || cust.email }}</span>
                <span class="so-approval-card__meta" style="display: inline; margin-left: 8px;">{{ cust.email }}</span>
              </div>
              <span class="so-mono">{{ cust.id }}</span>
            </div>

            <div v-if="subscriptionsFor(cust.id).length > 0" class="so-approval-card__meta">
              <span v-for="sub in subscriptionsFor(cust.id)" :key="sub.id" class="so-btn-group">
                <StatusBadge :status="sub.status" :tone="statusTone(sub.status)" />
                <span>{{ sub.planName }} · {{ formatCents(sub.amountCents, sub.currency) }}</span>
              </span>
            </div>

            <div v-if="chargesFor(cust.id).length > 0" class="so-timeline">
              <div v-for="ch in chargesFor(cust.id)" :key="ch.id" class="so-timeline-item">
                <div class="so-timeline-head">
                  <div>
                    <strong class="so-mono">{{ ch.id }}</strong>
                    <span style="margin-left: 8px;">{{ formatCents(ch.amountCents, ch.currency) }}</span>
                    <span v-if="ch.amountRefunded > 0" class="so-field-hint" style="margin-left: 6px;">
                      ({{ formatCents(ch.amountRefunded, ch.currency) }} refunded)
                    </span>
                  </div>
                  <div class="so-btn-group">
                    <StatusBadge :status="ch.status" :tone="statusTone(ch.status)" />
                    <a class="k-btn k-btn--ghost" :href="href(draftRefundPath(ch))" @click="go(draftRefundPath(ch), $event)">
                      Draft Refund <ArrowRight :size="12" aria-hidden="true" />
                    </a>
                  </div>
                </div>
                <p class="so-timeline-detail">{{ ch.description || 'Charge' }}</p>
              </div>
            </div>
          </article>
        </div>
      </ResourceSectionCard>
    </div>
  </ResourcePage>
</template>
