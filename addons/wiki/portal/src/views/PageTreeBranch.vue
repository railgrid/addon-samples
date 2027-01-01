<script setup lang="ts">
import { FileText, Pin } from 'lucide-vue-next'
import type { TreeNode } from '../addon'

defineOptions({ name: 'PageTreeBranch' })

defineProps<{
  nodes: TreeNode[]
  activeName?: string
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const emit = defineEmits<{
  select: [name: string]
}>()

function onClick(name: string, event: MouseEvent): void {
  if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button !== 0) return
  event.preventDefault()
  emit('select', name)
}
</script>

<template>
  <ul class="wk-tree-list">
    <li v-for="node in nodes" :key="node.page.metadata.name">
      <a
        class="wk-tree-link"
        :class="{ 'wk-tree-link--active': activeName === node.page.metadata.name }"
        :href="href(`pages/${encodeURIComponent(node.page.metadata.name)}`)"
        :aria-current="activeName === node.page.metadata.name ? 'page' : undefined"
        @click="onClick(node.page.metadata.name, $event)"
      >
        <Pin v-if="node.page.spec?.pinned" :size="12" aria-hidden="true" />
        <FileText v-else :size="12" aria-hidden="true" />
        <span class="wk-tree-link-text">{{ node.page.spec?.title || node.page.metadata.name }}</span>
      </a>
      <div v-if="node.children.length" class="wk-tree-children">
        <PageTreeBranch
          :nodes="node.children"
          :active-name="activeName"
          :href="href"
          :go="go"
          @select="emit('select', $event)"
        />
      </div>
    </li>
  </ul>
</template>
