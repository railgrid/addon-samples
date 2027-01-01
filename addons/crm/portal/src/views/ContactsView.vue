<script setup lang="ts">
import { confirmDialog } from '@portal/portalkit/confirm'
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceStatCards, { type ResourceStatCard } from '@portal/portalkit/ResourceStatCards.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTableDeleteButton from '@portal/portalkit/ResourceTableDeleteButton.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { Award, Crown, Download, Plus, Search, ShieldAlert, Users, X } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import {
  newContact,
  ROLE_OPTIONS,
  roleLabel,
  roleTone,
  slugify,
  type Account,
  type Contact,
  type ContactRole,
} from '../addon'
import { errorMessage, type CrmAPI } from '../api'
import type { CrmContext } from '../context'
import { downloadCsv } from '../lib/csv'
import { routePath } from '../routes'

const props = defineProps<{
  api: CrmAPI
  ctx: CrmContext
  selected?: string
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const emit = defineEmits<{ 'open-quick-jump': [] }>()

const { items, synced, error } = useWatchedCollection<Contact>(() => ({ fetch: props.ctx.fetch, target: props.api.watchContacts() }))
const { items: accounts } = useWatchedCollection<Account>(() => ({ fetch: props.ctx.fetch, target: props.api.watchAccounts() }))

const deleting = ref<Record<string, boolean>>({})
const deleteError = ref('')
const roleFilter = ref<'all' | ContactRole>('all')
const query = ref('')

const showCreate = ref(false)
const fullName = ref('')
const accountRef = ref('')
const email = ref('')
const title = ref('')
const phone = ref('')
const role = ref<ContactRole>('champion')
const formError = ref('')
const submitting = ref(false)

const accountOptions = computed(() =>
  accounts.value.map(a => ({ value: a.metadata.name, label: a.spec?.displayName || a.metadata.name })),
)
const roleOptions = ROLE_OPTIONS.map(o => ({ value: o.value, label: o.label }))
const roleFilterOptions: Array<{ value: 'all' | ContactRole; label: string }> = [
  { value: 'all', label: 'All Roles' },
  { value: 'champion', label: 'Champions' },
  { value: 'decision-maker', label: 'Decision Makers' },
  { value: 'influencer', label: 'Influencers' },
  { value: 'blocker', label: 'Blockers' },
]

const kpiCards = computed<ResourceStatCard[]>(() => {
  const list = items.value
  const champions = list.filter(c => c.spec?.role === 'champion').length
  const dms = list.filter(c => c.spec?.role === 'decision-maker').length
  const blockers = list.filter(c => c.spec?.role === 'blocker').length
  return [
    { id: 'total-contacts', label: 'Contacts', value: list.length, detail: `Across ${accounts.value.length} accounts`, icon: Users },
    { id: 'champions', label: 'Champions', value: champions, detail: 'Internal advocates', icon: Award, tone: 'success' },
    { id: 'decision-makers', label: 'Decision Makers', value: dms, detail: 'Commercial sign-off', icon: Crown },
    { id: 'blockers', label: 'Blockers', value: blockers, detail: 'Need risk mitigation', icon: ShieldAlert, tone: blockers > 0 ? 'warning' : 'success' },
  ]
})

const columns = [
  { key: 'fullName', label: 'Name', primary: true },
  { key: 'accountLabel', label: 'Account' },
  { key: 'role', label: 'Role' },
  { key: 'title', label: 'Title' },
  { key: 'email', label: 'Email' },
  { key: 'phone', label: 'Phone' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]

const rows = computed(() => {
  const q = query.value.trim().toLowerCase()
  return items.value
    .filter(c => {
      if (roleFilter.value !== 'all' && (c.spec?.role || 'influencer') !== roleFilter.value) return false
      if (!q) return true
      return (
        (c.spec?.fullName || c.metadata.name).toLowerCase().includes(q) ||
        (c.spec?.email || '').toLowerCase().includes(q) ||
        (c.spec?.title || '').toLowerCase().includes(q) ||
        (c.status?.accountDisplayName || c.spec?.accountRef || '').toLowerCase().includes(q)
      )
    })
    .map(c => ({
      name: c.metadata.name,
      uid: c.metadata.uid,
      fullName: c.spec?.fullName || c.metadata.name,
      accountRef: c.spec?.accountRef || '',
      accountLabel: c.status?.accountDisplayName || c.spec?.accountRef || '—',
      role: c.spec?.role || 'influencer',
      title: c.spec?.title || '—',
      email: c.spec?.email || '—',
      phone: c.spec?.phone || '—',
    }))
})

function exportContactsCsv() {
  downloadCsv(
    `crm-contacts-${new Date().toISOString().slice(0, 10)}.csv`,
    ['Name', 'Full Name', 'Account', 'Role', 'Title', 'Email', 'Phone'],
    rows.value.map(r => [
      r.name,
      r.fullName,
      r.accountLabel === '—' ? '' : r.accountLabel,
      roleLabel(r.role),
      r.title === '—' ? '' : r.title,
      r.email === '—' ? '' : r.email,
      r.phone === '—' ? '' : r.phone,
    ]),
  )
  toast('ok', `Exported ${rows.value.length} contacts to CSV.`)
}

function openCreate() {
  fullName.value = ''
  email.value = ''
  title.value = ''
  phone.value = ''
  role.value = 'champion'
  accountRef.value = accounts.value[0]?.metadata.name || ''
  formError.value = ''
  showCreate.value = true
}

async function create() {
  formError.value = ''
  if (!fullName.value.trim()) {
    formError.value = 'Full name is required.'
    return
  }
  if (!accountRef.value) {
    formError.value = 'Select an account.'
    return
  }
  const id = `${slugify(fullName.value, 'contact')}-${Math.random().toString(36).slice(2, 6)}`
  submitting.value = true
  try {
    await props.api.createContact(
      newContact(id, {
        accountRef: accountRef.value,
        fullName: fullName.value.trim(),
        email: email.value.trim() || undefined,
        title: title.value.trim() || undefined,
        phone: phone.value.trim() || undefined,
        role: role.value,
      }),
    )
    toast('ok', `Created contact ${fullName.value.trim()}.`)
    showCreate.value = false
  } catch (e) {
    formError.value = isKubeAlreadyExists(e) ? `Contact "${id}" already exists.` : errorMessage(e)
  } finally {
    submitting.value = false
  }
}

async function remove(row: Record<string, unknown>) {
  const objName = String(row.name)
  const label = String(row.fullName || objName)
  const ok = await confirmDialog({
    title: `Delete contact "${label}"?`,
    message: 'This contact will be removed from the workspace.',
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  deleteError.value = ''
  deleting.value = { ...deleting.value, [objName]: true }
  try {
    await props.api.deleteContact(objName, row.uid ? String(row.uid) : undefined)
    toast('info', `Deleted contact ${label}.`)
  } catch (e) {
    deleteError.value = `Could not delete ${label}: ${errorMessage(e)}`
  } finally {
    const next = { ...deleting.value }
    delete next[objName]
    deleting.value = next
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Contacts"
    subtitle="Stakeholders and buying committee members across your accounts."
    :loaded="synced"
    :error="error || null"
    :stale="synced && !!error"
  >
    <template #actions>
      <button class="k-btn k-btn--ghost" type="button" :disabled="!rows.length" @click="exportContactsCsv">
        <Download :size="14" aria-hidden="true" /> Export CSV
      </button>
      <button class="k-btn k-btn--ghost crm-kbd-trigger" type="button" @click="emit('open-quick-jump')">
        <Search :size="13" aria-hidden="true" /> Quick jump <kbd class="crm-kbd">⌘K</kbd>
      </button>
      <button class="k-btn k-btn--primary" type="button" @click="openCreate">
        <Plus :size="14" aria-hidden="true" /> New contact
      </button>
    </template>

    <div class="crm-sections">
      <ResourceStatCards :cards="kpiCards" aria-label="Buying committee metrics" />

      <div class="crm-toolbar">
        <div class="crm-toolbar__left">
          <div class="crm-search-wrap">
            <Search class="crm-search-icon" :size="14" aria-hidden="true" />
            <input
              v-model="query"
              class="k-input crm-search-input"
              type="search"
              placeholder="Search contacts by name, email, title, or account…"
              aria-label="Search contacts"
            />
          </div>
          <div class="crm-chip-row" role="group" aria-label="Filter by role">
            <button
              v-for="opt in roleFilterOptions"
              :key="opt.value"
              type="button"
              class="k-btn crm-chip"
              :class="roleFilter === opt.value ? 'k-btn--primary' : 'k-btn--ghost'"
              @click="roleFilter = opt.value"
            >
              {{ opt.label }}
            </button>
          </div>
        </div>
      </div>

      <InlineNotification v-if="deleteError" tone="error" :message="deleteError" dismissible @dismiss="deleteError = ''" />

      <ResourceTable
        :columns="columns"
        :rows="rows"
        aria-label="Contacts"
        row-key="name"
        :loaded="synced"
        empty-text="No contacts match your filters."
      >
        <template #fullName="{ row }">
          <strong>{{ row.fullName }}</strong>
          <span v-if="selected && row.name === selected" class="k-badge crm-badge--accent" style="margin-left: 6px">Selected</span>
        </template>
        <template #accountLabel="{ row }">
          <a
            v-if="row.accountRef"
            class="crm-inline-link"
            :href="href(routePath({ page: 'account-detail', name: String(row.accountRef) }))"
            @click.stop="go(routePath({ page: 'account-detail', name: String(row.accountRef) }), $event)"
          >
            {{ row.accountLabel }}
          </a>
          <span v-else>—</span>
        </template>
        <template #role="{ value }">
          <span class="k-badge" :class="roleTone(String(value))">{{ roleLabel(String(value)) }}</span>
        </template>
        <template #actions="{ row }">
          <div class="crm-row-actions">
            <ResourceTableDeleteButton
              :label="`Delete contact ${String(row.fullName)}`"
              :busy-label="`Deleting ${String(row.fullName)}…`"
              :busy="!!deleting[String(row.name)]"
              :disabled="!!deleting[String(row.name)]"
              @click="remove(row)"
            />
          </div>
        </template>
      </ResourceTable>
    </div>

    <div v-if="showCreate" class="crm-modal-backdrop" role="dialog" aria-modal="true" aria-label="New contact" @click.self="showCreate = false">
      <form class="crm-modal" @submit.prevent="create">
        <div class="crm-modal__header">
          <h3 class="crm-modal__title">New contact</h3>
          <button class="k-btn k-btn--text" type="button" aria-label="Close" @click="showCreate = false">
            <X :size="16" aria-hidden="true" />
          </button>
        </div>
        <div class="crm-field-grid">
          <label class="crm-field">
            <span class="crm-field-label">Full name</span>
            <input v-model="fullName" class="k-input" type="text" placeholder="Maya Patel" required />
          </label>
          <label class="crm-field">
            <span class="crm-field-label">Account</span>
            <FormSelect
              v-model="accountRef"
              :options="accountOptions"
              placeholder="Select account…"
              aria-label="Account"
            />
          </label>
        </div>
        <div class="crm-field-grid">
          <label class="crm-field">
            <span class="crm-field-label">Email</span>
            <input v-model="email" class="k-input" type="email" placeholder="maya@company.io" />
          </label>
          <label class="crm-field">
            <span class="crm-field-label">Job title</span>
            <input v-model="title" class="k-input" type="text" placeholder="VP of Engineering" />
          </label>
        </div>
        <div class="crm-field-grid">
          <label class="crm-field">
            <span class="crm-field-label">Phone</span>
            <input v-model="phone" class="k-input" type="tel" placeholder="+1 415-555-0142" />
          </label>
          <label class="crm-field">
            <span class="crm-field-label">Buying role</span>
            <FormSelect
              :model-value="role"
              :options="roleOptions"
              aria-label="Buying role"
              @update:model-value="role = $event as ContactRole"
            />
          </label>
        </div>
        <InlineNotification v-if="formError" tone="error" :message="formError" />
        <div class="crm-modal__actions">
          <button class="k-btn k-btn--ghost" type="button" @click="showCreate = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="submitting || !accountOptions.length">
            {{ submitting ? 'Creating…' : 'Create contact' }}
          </button>
        </div>
      </form>
    </div>
  </ResourcePage>
</template>
