<script setup lang="ts">
import { Building2, Handshake, Search, User, X } from 'lucide-vue-next'
import { computed, nextTick, ref, watch } from 'vue'
import { STAGE_LABELS, formatMoney, type Account, type Contact, type Deal } from '../addon'
import { routePath } from '../routes'

interface JumpItem {
  id: string
  kind: 'Deal' | 'Account' | 'Contact'
  title: string
  subtitle: string
  meta?: string
  path: string
}

const props = defineProps<{
  open: boolean
  deals: Deal[]
  accounts: Account[]
  contacts: Contact[]
}>()

const emit = defineEmits<{
  close: []
  navigate: [path: string]
}>()

const query = ref('')
const activeIndex = ref(0)
const inputEl = ref<HTMLInputElement | null>(null)

watch(
  () => props.open,
  async isOpen => {
    if (!isOpen) return
    query.value = ''
    activeIndex.value = 0
    await nextTick()
    inputEl.value?.focus()
  },
)

const allItems = computed<JumpItem[]>(() => {
  const acctMap = new Map(props.accounts.map(a => [a.metadata.name, a.spec?.displayName || a.metadata.name]))
  const deals: JumpItem[] = props.deals.map(d => ({
    id: `deal:${d.metadata.name}`,
    kind: 'Deal',
    title: d.spec?.displayName || d.metadata.name,
    subtitle: [acctMap.get(d.spec?.accountRef || '') || d.spec?.accountRef, STAGE_LABELS[d.spec?.stage ?? 'lead']].filter(Boolean).join(' · '),
    meta: formatMoney(d.spec?.amountCents ?? 0, d.spec?.currency),
    path: routePath({ page: 'deal-detail', name: d.metadata.name }),
  }))
  const accounts: JumpItem[] = props.accounts.map(a => ({
    id: `account:${a.metadata.name}`,
    kind: 'Account',
    title: a.spec?.displayName || a.metadata.name,
    subtitle: [a.spec?.industry, a.spec?.domain].filter(Boolean).join(' · ') || 'Account',
    meta: a.spec?.arrCents ? formatMoney(a.spec.arrCents) : undefined,
    path: routePath({ page: 'account-detail', name: a.metadata.name }),
  }))
  const contacts: JumpItem[] = props.contacts.map(c => ({
    id: `contact:${c.metadata.name}`,
    kind: 'Contact',
    title: c.spec?.fullName || c.metadata.name,
    subtitle: [c.spec?.title, c.status?.accountDisplayName || c.spec?.accountRef, c.spec?.email].filter(Boolean).join(' · '),
    meta: c.spec?.role,
    path: routePath({ page: 'contacts', selected: c.metadata.name }),
  }))
  return [...deals, ...accounts, ...contacts]
})

const results = computed(() => {
  const q = query.value.trim().toLowerCase()
  const list = q
    ? allItems.value.filter(
        it =>
          it.title.toLowerCase().includes(q) ||
          it.subtitle.toLowerCase().includes(q) ||
          it.kind.toLowerCase().includes(q),
      )
    : allItems.value
  return list.slice(0, 18)
})

watch(results, () => {
  activeIndex.value = 0
})

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    e.preventDefault()
    emit('close')
  } else if (e.key === 'ArrowDown') {
    e.preventDefault()
    if (results.value.length) activeIndex.value = (activeIndex.value + 1) % results.value.length
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    if (results.value.length) activeIndex.value = (activeIndex.value - 1 + results.value.length) % results.value.length
  } else if (e.key === 'Enter') {
    const item = results.value[activeIndex.value]
    if (item) {
      e.preventDefault()
      select(item)
    }
  }
}

function select(item: JumpItem) {
  emit('navigate', item.path)
  emit('close')
}

function iconFor(kind: JumpItem['kind']) {
  if (kind === 'Deal') return Handshake
  if (kind === 'Account') return Building2
  return User
}
</script>

<template>
  <div v-if="open" class="crm-modal-backdrop" role="dialog" aria-modal="true" aria-label="Quick Jump" @click.self="emit('close')">
    <div class="crm-cmd" @keydown="onKeydown">
      <div class="crm-cmd__input-row">
        <Search :size="16" class="crm-cmd__icon" aria-hidden="true" />
        <input
          ref="inputEl"
          v-model="query"
          class="crm-cmd__input"
          type="text"
          placeholder="Jump to a deal, account, or contact…"
          aria-label="Quick jump search"
        />
        <button class="k-btn k-btn--text" type="button" aria-label="Close quick jump" @click="emit('close')">
          <X :size="15" aria-hidden="true" />
        </button>
      </div>

      <div class="crm-cmd__list" role="listbox" aria-label="Search results">
        <p v-if="!results.length" class="crm-cmd__empty">No matching deals, accounts, or contacts.</p>
        <button
          v-for="(item, idx) in results"
          :key="item.id"
          type="button"
          class="crm-cmd__item"
          :class="{ 'crm-cmd__item--active': idx === activeIndex }"
          role="option"
          :aria-selected="idx === activeIndex"
          @mouseenter="activeIndex = idx"
          @click="select(item)"
        >
          <span class="crm-cmd__item-left">
            <span class="crm-cmd__item-icon">
              <component :is="iconFor(item.kind)" :size="14" aria-hidden="true" />
            </span>
            <span class="crm-cmd__item-text">
              <span class="crm-cmd__item-title">{{ item.title }}</span>
              <span class="crm-cmd__item-sub">{{ item.subtitle }}</span>
            </span>
          </span>
          <span class="crm-cmd__item-right">
            <span v-if="item.meta" class="crm-cmd__meta">{{ item.meta }}</span>
            <span class="k-badge k-badge--muted">{{ item.kind }}</span>
          </span>
        </button>
      </div>

      <footer class="crm-cmd__footer">
        <span><kbd class="crm-kbd">↑↓</kbd> navigate</span>
        <span><kbd class="crm-kbd">↵</kbd> open</span>
        <span><kbd class="crm-kbd">esc</kbd> close</span>
      </footer>
    </div>
  </div>
</template>
