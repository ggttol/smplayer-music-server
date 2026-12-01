<script setup lang="ts">
import { Star } from 'lucide-vue-next'
import { rate, ratingOf, loadRatings } from '../stores/ratings'

const props = defineProps<{ kind: 'track' | 'album' | 'artist'; id: number; size?: number }>()
loadRatings()
</script>

<template>
  <div class="stars" title="评分（再点一次清除）">
    <button v-for="n in 5" :key="n" :class="{ on: ratingOf(props.kind, props.id) >= n }" :aria-label="`${n} 星`" @click.stop="rate(props.kind, props.id, n)">
      <Star :size="props.size ?? 18" />
    </button>
  </div>
</template>

<style scoped>
.stars {
  display: inline-flex;
  gap: 2px;
}
button {
  padding: 3px;
  color: var(--text-3);
  line-height: 0;
}
button:hover {
  color: var(--text-2);
}
button.on {
  color: #f5b400;
}
button.on :deep(svg) {
  fill: currentColor;
}
</style>
