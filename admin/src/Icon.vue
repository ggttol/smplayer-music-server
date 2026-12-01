<script setup lang="ts">
// One stroke icon set for the console (24px grid), so every icon has the same weight.
const paths: Record<string, string> = {
  home: 'M4 4h7v7H4zM13 4h7v4h-7zM13 11h7v9h-7zM4 14h7v6H4z',
  users: 'M9 4a3.5 3.5 0 1 0 0 7 3.5 3.5 0 0 0 0-7zM2.5 20c0-3.6 2.9-6 6.5-6s6.500 2.400 6.500 6M16 4.500a3.500 3.500 0 0 1 0 6.500M18 14.500c2.100.700 3.500 2.600 3.500 5.500',
  jobs: 'M3 12h4l3-8 4 16 3-8h4',
  lyrics: 'M5 5h14a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1h-7l-4 3.500V17H5a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1z',
  system: 'M6 4v6M6 14v6M12 4v2M12 10v10M18 4v9M18 17v3M6 10a2 2 0 1 0 0 4 2 2 0 0 0 0-4zM12 6a2 2 0 1 0 0 4 2 2 0 0 0 0-4zM18 13a2 2 0 1 0 0 4 2 2 0 0 0 0-4z',
  out: 'M8 16L17 7M9 7h8v8',
  search: 'M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM20 20l-3.500-3.500',
  close: 'M6 6l12 12M18 6L6 18',
  down: 'M6 9l6 6 6-6',
  up: 'M6 15l6-6 6 6',
  check: 'M5 12.500l4.500 4.500L19 7.500',
}
defineProps<{ name: string; size?: number }>()
</script>

<template>
  <svg aria-hidden="true" :width="size ?? 18" :height="size ?? 18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
    <path :d="paths[name]" />
  </svg>
</template>
