<script setup lang="ts">
import { Eye, Heart, PartyPopper, Rocket, ThumbsUp } from 'lucide-vue-next'
import type { Component } from 'vue'
import { EMOJI_META, type ReactionEmoji, type ReactionSummary } from '../addon'

const ICONS: Record<ReactionEmoji, Component> = {
  rocket: Rocket,
  heart: Heart,
  celebrate: PartyPopper,
  eyes: Eye,
  thumbsup: ThumbsUp,
}

const props = defineProps<{
  reactions: ReactionSummary[]
  busyEmoji?: ReactionEmoji | null
}>()

const emit = defineEmits<{
  toggle: [emoji: ReactionEmoji]
}>()

function entryFor(key: ReactionEmoji): ReactionSummary {
  return props.reactions.find(r => r.emoji === key) ?? { emoji: key, count: 0, reacted: false }
}
</script>

<template>
  <div class="cl-reactions" role="group" aria-label="Reactions">
    <button
      v-for="meta in EMOJI_META"
      :key="meta.key"
      type="button"
      class="cl-reaction-btn"
      :class="{ 'cl-reaction-btn--active': entryFor(meta.key).reacted }"
      :disabled="busyEmoji === meta.key"
      :aria-pressed="entryFor(meta.key).reacted"
      :title="meta.label"
      @click="emit('toggle', meta.key)"
    >
      <component :is="ICONS[meta.key]" :size="14" :stroke-width="1.9" aria-hidden="true" />
      <span class="cl-reaction-count">{{ entryFor(meta.key).count }}</span>
    </button>
  </div>
</template>
