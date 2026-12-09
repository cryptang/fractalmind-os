<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useSiteLang } from '../composables/useSiteLang'
import FlagshipNav from './FlagshipNav.vue'
import SpatialHero from './SpatialHero.vue'
import ManifestoChapter from './ManifestoChapter.vue'
import AppShowcaseChapter from './AppShowcaseChapter.vue'
import SpatialPlanesChapter from './SpatialPlanesChapter.vue'
import LoopAndStackChapter from './LoopAndStackChapter.vue'
import TerminalAndProofChapter from './TerminalAndProofChapter.vue'
import FlagshipFooter from './FlagshipFooter.vue'

const { initSiteLang } = useSiteLang()
const rootRef = ref<HTMLElement | null>(null)
let observer: IntersectionObserver | null = null

onMounted(() => {
  initSiteLang()

  const root = rootRef.value
  if (!root || typeof window === 'undefined') return

  const reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches
  const targets = Array.from(root.querySelectorAll<HTMLElement>('.fs-reveal'))

  if (reduceMotion || typeof IntersectionObserver === 'undefined') {
    targets.forEach((el) => el.classList.add('fs-revealed'))
    return
  }

  targets.forEach((el) => {
    const rect = el.getBoundingClientRect()
    if (rect.top < window.innerHeight * 0.95) {
      el.classList.add('fs-revealed')
    } else {
      el.classList.add('fs-reveal-pending')
    }
  })

  observer = new IntersectionObserver(
    (entries) => {
      for (const entry of entries) {
        if (entry.isIntersecting) {
          entry.target.classList.add('fs-revealed')
          observer?.unobserve(entry.target)
        }
      }
    },
    { threshold: 0.01, rootMargin: '140px 0px 140px 0px' },
  )

  targets.forEach((el) => {
    if (!el.classList.contains('fs-revealed')) {
      observer?.observe(el)
    }
  })
})

onUnmounted(() => {
  observer?.disconnect()
})
</script>

<template>
  <div ref="rootRef" class="fs-page">
    <FlagshipNav />
    <main>
      <SpatialHero />
      <ManifestoChapter />
      <AppShowcaseChapter />
      <SpatialPlanesChapter />
      <LoopAndStackChapter />
      <TerminalAndProofChapter />
    </main>
    <FlagshipFooter />
  </div>
</template>
