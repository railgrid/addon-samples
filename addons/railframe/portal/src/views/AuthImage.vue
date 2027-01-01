<script setup lang="ts">
// Fetches a Railframe thumbnail through ctx.fetch (authenticated kcp proxy)
// and binds an object URL so private workspace images never leak via raw <img src>.
import { onBeforeUnmount, ref, watch } from 'vue'
import type { RailframeAPI } from '../api'

const props = defineProps<{
  api: RailframeAPI
  thumbnailId: string
  alt: string
}>()

const objectUrl = ref<string | null>(null)
const loading = ref(true)
const failed = ref(false)

let activeController: AbortController | null = null

function revokeCurrent() {
  if (objectUrl.value) {
    URL.revokeObjectURL(objectUrl.value)
    objectUrl.value = null
  }
}

async function loadImage(id: string) {
  activeController?.abort()
  revokeCurrent()
  failed.value = false
  loading.value = true

  if (!id) {
    loading.value = false
    failed.value = true
    return
  }

  const controller = new AbortController()
  activeController = controller
  try {
    const url = await props.api.fetchThumbnailBlobUrl(id, controller.signal)
    if (controller.signal.aborted) {
      URL.revokeObjectURL(url)
      return
    }
    objectUrl.value = url
  } catch {
    if (!controller.signal.aborted) {
      failed.value = true
    }
  } finally {
    if (!controller.signal.aborted) {
      loading.value = false
    }
  }
}

watch(
  () => props.thumbnailId,
  id => {
    void loadImage(id)
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  activeController?.abort()
  revokeCurrent()
})
</script>

<template>
  <img v-if="objectUrl" :src="objectUrl" :alt="alt" loading="lazy" />
  <span v-else-if="loading" class="rf-mono" style="color: #a1a1aa; font-size: 11px;">Loading…</span>
  <span v-else-if="failed" class="rf-mono" style="color: #a1a1aa; font-size: 11px;">Unavailable</span>
</template>
