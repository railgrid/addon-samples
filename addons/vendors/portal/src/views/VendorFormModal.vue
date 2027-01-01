<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { computed, reactive, ref, watch } from 'vue'
import {
  CATEGORY_OPTIONS,
  DATA_CLASS_OPTIONS,
  NAME_PATTERN,
  RISK_TIER_OPTIONS,
  STATUS_OPTIONS,
  newVendorObject,
  parseUsdToCents,
  type DataClassification,
  type RiskTier,
  type Vendor,
  type VendorCategory,
  type VendorLifecycle,
} from '../addon'
import { errorMessage, type VendorsAPI } from '../api'

const props = defineProps<{
  open: boolean
  api: VendorsAPI
  existing?: Vendor | null
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
  saved: [vendor: Vendor]
}>()

const form = reactive({
  name: '',
  displayName: '',
  domain: '',
  category: 'infrastructure' as VendorCategory,
  department: '',
  ownerEmail: '',
  status: 'under_review' as VendorLifecycle,
  riskTier: 'medium' as RiskTier,
  dataClassification: 'internal' as DataClassification,
  annualSpendUsd: '',
  contractStartDate: '',
  renewalDate: '',
  autoRenew: true,
  soc2ExpiresAt: '',
  dpaSigned: false,
  dpaExpiresAt: '',
  ssoEnabled: true,
  subprocessor: false,
  notes: '',
})

const saving = ref(false)
const err = ref('')

const isEdit = computed(() => Boolean(props.existing?.metadata?.name))

function resetForm() {
  err.value = ''
  const v = props.existing
  if (v) {
    form.name = v.metadata.name
    form.displayName = v.spec?.displayName ?? v.metadata.name
    form.domain = v.spec?.domain ?? ''
    form.category = (v.spec?.category ?? 'other') as VendorCategory
    form.department = v.spec?.department ?? ''
    form.ownerEmail = v.spec?.ownerEmail ?? ''
    form.status = (v.spec?.status ?? 'under_review') as VendorLifecycle
    form.riskTier = (v.spec?.riskTier ?? 'medium') as RiskTier
    form.dataClassification = (v.spec?.dataClassification ?? 'internal') as DataClassification
    form.annualSpendUsd = v.spec?.annualSpendCents ? (v.spec.annualSpendCents / 100).toFixed(v.spec.annualSpendCents % 100 === 0 ? 0 : 2) : ''
    form.contractStartDate = v.spec?.contractStartDate ?? ''
    form.renewalDate = v.spec?.renewalDate ?? ''
    form.autoRenew = Boolean(v.spec?.autoRenew)
    form.soc2ExpiresAt = v.spec?.soc2ExpiresAt ?? ''
    form.dpaSigned = Boolean(v.spec?.dpaSigned)
    form.dpaExpiresAt = v.spec?.dpaExpiresAt ?? ''
    form.ssoEnabled = Boolean(v.spec?.ssoEnabled)
    form.subprocessor = Boolean(v.spec?.subprocessor)
    form.notes = v.spec?.notes ?? ''
  } else {
    form.name = ''
    form.displayName = ''
    form.domain = ''
    form.category = 'infrastructure'
    form.department = ''
    form.ownerEmail = ''
    form.status = 'under_review'
    form.riskTier = 'medium'
    form.dataClassification = 'internal'
    form.annualSpendUsd = ''
    form.contractStartDate = ''
    form.renewalDate = ''
    form.autoRenew = true
    form.soc2ExpiresAt = ''
    form.dpaSigned = false
    form.dpaExpiresAt = ''
    form.ssoEnabled = true
    form.subprocessor = false
    form.notes = ''
  }
}

watch(
  () => props.open,
  open => {
    if (open) resetForm()
  },
  { immediate: true },
)

function suggestName() {
  if (isEdit.value || form.name) return
  form.name = form.displayName
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 63)
}

async function submit() {
  err.value = ''
  const displayName = form.displayName.trim()
  const objectName = (isEdit.value ? props.existing!.metadata.name : form.name.trim()).toLowerCase()
  if (!displayName) {
    err.value = 'Display name is required.'
    return
  }
  if (!NAME_PATTERN.test(objectName)) {
    err.value = 'Object name must be a lowercase DNS label (letters, digits, hyphens).'
    return
  }
  let annualSpendCents = 0
  try {
    annualSpendCents = parseUsdToCents(form.annualSpendUsd)
  } catch (e) {
    err.value = errorMessage(e)
    return
  }

  const spec = {
    displayName,
    slug: objectName,
    domain: form.domain.trim(),
    category: form.category,
    department: form.department.trim(),
    ownerEmail: form.ownerEmail.trim(),
    status: form.status,
    riskTier: form.riskTier,
    dataClassification: form.dataClassification,
    annualSpendCents,
    contractStartDate: form.contractStartDate.trim(),
    renewalDate: form.renewalDate.trim(),
    autoRenew: form.autoRenew,
    soc2ExpiresAt: form.soc2ExpiresAt.trim(),
    dpaSigned: form.dpaSigned,
    dpaExpiresAt: form.dpaSigned ? form.dpaExpiresAt.trim() : '',
    ssoEnabled: form.ssoEnabled,
    subprocessor: form.subprocessor,
    notes: form.notes.trim(),
  }

  saving.value = true
  try {
    const saved = isEdit.value
      ? await props.api.updateVendor({ ...props.existing!, spec })
      : await props.api.createVendor(newVendorObject(objectName, spec))
    emit('saved', saved)
    emit('update:open', false)
  } catch (e) {
    err.value = errorMessage(e)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <ModalDialog
    :open="open"
    panel-class="vn-modal"
    :title="isEdit ? `Edit ${existing?.spec?.displayName || existing?.metadata?.name}` : 'New SaaS vendor'"
    description="Track contract spend, renewals, data classification, and compliance posture (SOC 2, DPA, SSO)."
    size="lg"
    :busy="saving"
    @update:open="emit('update:open', $event)"
  >
    <form class="vn-form-grid" @submit.prevent="submit">
      <div class="vn-field">
        <label class="vn-field-label" for="vn-display-name">Display name</label>
        <input
          id="vn-display-name"
          v-model="form.displayName"
          class="k-input"
          placeholder="Datadog"
          required
          @blur="suggestName"
        />
      </div>
      <div class="vn-field">
        <label class="vn-field-label" for="vn-name">Resource name</label>
        <input
          id="vn-name"
          v-model="form.name"
          class="k-input"
          placeholder="datadog"
          :disabled="isEdit"
          required
        />
      </div>
      <div class="vn-field">
        <label class="vn-field-label" for="vn-domain">Domain</label>
        <input id="vn-domain" v-model="form.domain" class="k-input" placeholder="datadoghq.com" />
      </div>
      <div class="vn-field">
        <label class="vn-field-label" for="vn-spend">Annual spend (USD)</label>
        <input id="vn-spend" v-model="form.annualSpendUsd" class="k-input" placeholder="48000" inputmode="decimal" />
      </div>
      <div class="vn-field">
        <span class="vn-field-label">Category</span>
        <FormSelect v-model="form.category" :options="CATEGORY_OPTIONS" aria-label="Category" />
      </div>
      <div class="vn-field">
        <span class="vn-field-label">Lifecycle status</span>
        <FormSelect v-model="form.status" :options="STATUS_OPTIONS" aria-label="Lifecycle status" />
      </div>
      <div class="vn-field">
        <span class="vn-field-label">Inherent risk tier</span>
        <FormSelect v-model="form.riskTier" :options="RISK_TIER_OPTIONS" aria-label="Inherent risk tier" />
      </div>
      <div class="vn-field">
        <span class="vn-field-label">Data classification</span>
        <FormSelect v-model="form.dataClassification" :options="DATA_CLASS_OPTIONS" aria-label="Data classification" />
      </div>
      <div class="vn-field">
        <label class="vn-field-label" for="vn-dept">Department</label>
        <input id="vn-dept" v-model="form.department" class="k-input" placeholder="Engineering" />
      </div>
      <div class="vn-field">
        <label class="vn-field-label" for="vn-owner">Owner email</label>
        <input id="vn-owner" v-model="form.ownerEmail" class="k-input" type="email" placeholder="owner@company.com" />
      </div>
      <div class="vn-field">
        <label class="vn-field-label" for="vn-start">Contract start date</label>
        <input id="vn-start" v-model="form.contractStartDate" class="k-input" type="date" />
      </div>
      <div class="vn-field">
        <label class="vn-field-label" for="vn-renewal">Renewal date</label>
        <input id="vn-renewal" v-model="form.renewalDate" class="k-input" type="date" />
      </div>
      <div class="vn-field">
        <label class="vn-field-label" for="vn-soc2">SOC 2 expiration date</label>
        <input id="vn-soc2" v-model="form.soc2ExpiresAt" class="k-input" type="date" />
      </div>
      <div class="vn-field">
        <label class="vn-field-label" for="vn-dpa-exp">DPA expiration date</label>
        <input id="vn-dpa-exp" v-model="form.dpaExpiresAt" class="k-input" type="date" :disabled="!form.dpaSigned" />
      </div>
      <div class="vn-field vn-form-span-2">
        <div class="vn-checkbox-row">
          <label class="vn-checkbox">
            <input v-model="form.dpaSigned" type="checkbox" />
            <span>DPA signed</span>
          </label>
          <label class="vn-checkbox">
            <input v-model="form.ssoEnabled" type="checkbox" />
            <span>SSO enforced</span>
          </label>
          <label class="vn-checkbox">
            <input v-model="form.subprocessor" type="checkbox" />
            <span>Subprocessor</span>
          </label>
          <label class="vn-checkbox">
            <input v-model="form.autoRenew" type="checkbox" />
            <span>Auto-renew</span>
          </label>
        </div>
      </div>
      <div class="vn-field vn-form-span-2">
        <label class="vn-field-label" for="vn-notes">Notes</label>
        <textarea id="vn-notes" v-model="form.notes" class="k-input" rows="2" placeholder="Contract context, security notes, or exceptions" />
      </div>
      <p v-if="err" class="vn-field-error vn-form-span-2">{{ err }}</p>
      <div class="vn-modal-footer vn-form-span-2">
        <button type="button" class="k-btn k-btn--ghost" :disabled="saving" @click="emit('update:open', false)">Cancel</button>
        <button type="submit" class="k-btn k-btn--primary" :disabled="saving">
          {{ saving ? 'Saving…' : isEdit ? 'Save changes' : 'Create vendor' }}
        </button>
      </div>
    </form>
  </ModalDialog>
</template>
