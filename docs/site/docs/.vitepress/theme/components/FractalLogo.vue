<script setup lang="ts">
withDefaults(
  defineProps<{
    size?: number | string
    idPrefix?: string
  }>(),
  {
    size: 28,
    idPrefix: 'fs-logo',
  },
)
</script>

<template>
  <svg
    :width="size"
    :height="size"
    viewBox="0 0 32 32"
    fill="none"
    xmlns="http://www.w3.org/2000/svg"
    aria-hidden="true"
  >
    <defs>
      <linearGradient
        :id="`${idPrefix}-stroke`"
        gradientUnits="userSpaceOnUse"
        x1="3"
        y1="3"
        x2="29"
        y2="29"
      >
        <stop offset="0" stop-color="#ffffff" />
        <stop offset="0.65" stop-color="#d4d4d8" />
        <stop offset="1" stop-color="#71717a" />
      </linearGradient>
    </defs>
    <rect
      x="2"
      y="2"
      width="28"
      height="28"
      rx="7.5"
      fill="#050507"
      :stroke="`url(#${idPrefix}-stroke)`"
      stroke-width="1.5"
    />
    <rect x="7.5" y="7.5" width="8.4" height="8.4" rx="1.7" fill="#f5f5f7" />
    <rect x="17.1" y="17.1" width="4.8" height="4.8" rx="1.1" fill="#d4d4d8" />
    <rect x="22.8" y="22.8" width="2.4" height="2.4" rx="0.6" fill="#7dd3fc" />
  </svg>
</template>
