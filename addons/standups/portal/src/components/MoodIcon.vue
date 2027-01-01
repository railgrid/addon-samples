<script setup lang="ts">
import { CloudRain, Frown, Meh, Smile, Sparkles } from 'lucide-vue-next'
import { computed } from 'vue'
import { moodLabel } from '../addon'

const props = withDefaults(defineProps<{
  mood: number
  size?: number
  showLabel?: boolean
}>(), {
  size: 14,
  showLabel: false,
})

const icon = computed(() => {
  switch (Math.round(props.mood)) {
    case 5: return Sparkles
    case 4: return Smile
    case 3: return Meh
    case 2: return Frown
    default: return CloudRain
  }
})
const label = computed(() => moodLabel(Math.round(props.mood)))
const toneClass = computed(() => `su-mood-pill--${Math.min(5, Math.max(1, Math.round(props.mood || 3)))}`)
</script>

<template>
  <span class="su-mood-pill" :class="toneClass" :title="`Mood ${mood}/5 — ${label}`">
    <component :is="icon" :size="size" aria-hidden="true" />
    <span v-if="showLabel">{{ label }} ({{ mood }}/5)</span>
    <span v-else>{{ mood }}/5</span>
  </span>
</template>
