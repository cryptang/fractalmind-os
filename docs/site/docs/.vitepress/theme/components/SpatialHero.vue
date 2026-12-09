<script setup lang="ts">
import { computed, ref } from 'vue'
import { withBase } from 'vitepress'
import { useSiteLang } from '../composables/useSiteLang'
import { SITE_CONTENT } from '../data/siteContent'
import FractalSculpture3D from './FractalSculpture3D.vue'

const { lang } = useSiteLang()
const content = computed(() => SITE_CONTENT[lang.value].hero)

const activeDepth = ref(2) // Default L2 Organization
const currentDepth = computed(() => content.value.depths[activeDepth.value] || content.value.depths[0])
</script>

<template>
  <section class="spatial-hero">
    <FractalSculpture3D :active-depth="activeDepth" />
    <div class="hero-scrim" aria-hidden="true"></div>

    <div class="fs-container hero-stage">
      <!-- Top Minimal Telemetry Whisper -->
      <div class="hero-status">
        <span class="live-dot" aria-hidden="true"></span>
        <span>{{ content.status }}</span>
      </div>

      <!-- Sculptural Centerpiece Headline -->
      <div class="hero-center">
        <h1 class="hero-h1">
          <span>{{ content.titleTop }}</span>
          <span class="hero-h1-silver">{{ content.titleBottom }}</span>
        </h1>
        <p class="hero-sub">{{ content.subtitle }}</p>

        <div class="hero-ctas">
          <a :href="withBase('/guide/quick-start')" class="fs-pill fs-pill-white">
            <span>{{ content.ctaPrimary }}</span>
            <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true">
              <path d="M3.5 8h9M8.5 4l4 4-4 4" stroke-linecap="round" stroke-linejoin="round" />
            </svg>
          </a>
          <a
            href="https://fractalmind-labs.github.io/fractalmind-os/explorer/"
            class="fs-pill fs-pill-glass"
            target="_blank"
            rel="noopener"
          >
            <span>{{ content.ctaSecondary }}</span>
            <svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true">
              <path d="M5.5 3.5h7v7M12.5 3.5L4 12" stroke-linecap="round" stroke-linejoin="round" />
            </svg>
          </a>
        </div>
      </div>

      <!-- Bottom Interactive 3D Depth Scrubber -->
      <div class="depth-dock">
        <div class="depth-tabs" role="tablist" :aria-label="content.depthPrompt">
          <button
            v-for="item in content.depths"
            :key="item.code"
            type="button"
            role="tab"
            class="depth-tab"
            :class="{ active: activeDepth === item.index }"
            :aria-selected="activeDepth === item.index"
            @click="activeDepth = item.index"
          >
            <span class="dt-code">{{ item.code }}</span>
            <span class="dt-label">{{ item.label }}</span>
          </button>
        </div>

        <div class="depth-readout" role="tabpanel">
          <span class="dr-surface">{{ currentDepth.surface }}</span>
          <span class="dr-text">{{ currentDepth.readout }}</span>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.spatial-hero {
  position: relative;
  min-height: 100svh;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  background: var(--fs-void);
  border-bottom: 1px solid var(--fs-hairline);
  overflow: hidden;
}

.hero-scrim {
  position: absolute;
  inset: 0;
  background:
    radial-gradient(circle at 50% 44%, rgba(0, 0, 0, 0.22) 0%, rgba(0, 0, 0, 0.68) 65%, #000000 100%),
    linear-gradient(180deg, rgba(0, 0, 0, 0.45) 0%, transparent 25%, transparent 70%, rgba(0, 0, 0, 0.88) 100%);
  pointer-events: none;
  z-index: 1;
}

.hero-stage {
  position: relative;
  z-index: 2;
  width: 100%;
  min-height: 100svh;
  padding-top: 96px;
  padding-bottom: 36px;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  align-items: center;
}

.hero-status {
  display: inline-flex;
  align-items: center;
  gap: 9px;
  font-family: var(--vp-font-family-mono);
  font-size: 0.7rem;
  letter-spacing: 0.12em;
  color: var(--fs-silver);
  padding: 6px 14px;
  border-radius: 999px;
  border: 1px solid var(--fs-hairline);
  background: rgba(5, 5, 7, 0.58);
  backdrop-filter: blur(12px);
}

.live-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--fs-ok);
  box-shadow: 0 0 10px rgba(52, 211, 153, 0.7);
}

.hero-center {
  text-align: center;
  max-width: 880px;
  margin: auto 0;
  padding: 24px 0;
}

.hero-h1 {
  font-size: clamp(3rem, 7.2vw, 6.1rem);
  font-weight: 500;
  line-height: 1.03;
  letter-spacing: -0.045em;
  color: #ffffff;
  display: flex;
  flex-direction: column;
  align-items: center;
  margin-bottom: 24px;
}

.hero-h1-silver {
  background: linear-gradient(180deg, #ffffff 0%, #f5f5f7 48%, rgba(255, 255, 255, 0.58) 100%);
  -webkit-background-clip: text;
  background-clip: text;
  -webkit-text-fill-color: transparent;
}

.hero-sub {
  margin: 0 auto 36px;
  max-width: 600px;
  font-size: clamp(1.02rem, 1.45vw, 1.2rem);
  font-weight: 400;
  line-height: 1.6;
  color: rgba(245, 245, 247, 0.72);
}

.hero-ctas {
  display: flex;
  justify-content: center;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}

/* Bottom Interactive Scale Scrubber */
.depth-dock {
  width: 100%;
  max-width: 820px;
  border-top: 1px solid var(--fs-hairline);
  padding-top: 18px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.depth-tabs {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 8px;
}

.depth-tab {
  position: relative;
  text-align: left;
  padding: 10px 12px;
  border: 0;
  border-top: 1.5px solid transparent;
  background: rgba(255, 255, 255, 0.02);
  border-radius: 10px;
  cursor: pointer;
  display: flex;
  align-items: baseline;
  gap: 8px;
  transition:
    background-color 0.2s ease,
    border-color 0.2s ease;
}

.depth-tab:hover {
  background: rgba(255, 255, 255, 0.05);
}

.depth-tab.active {
  background: rgba(255, 255, 255, 0.07);
  border-top-color: var(--fs-ice);
}

.depth-tab:focus-visible {
  outline: 2px solid var(--fs-ice);
  outline-offset: 2px;
}

.dt-code {
  font-family: var(--vp-font-family-mono);
  font-size: 0.72rem;
  font-weight: 600;
  color: var(--fs-ice);
}

.dt-label {
  font-size: 0.84rem;
  font-weight: 500;
  color: var(--fs-silver);
}

.depth-tab.active .dt-label {
  color: #ffffff;
}

.depth-readout {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
  padding: 0 4px;
}

.dr-surface {
  font-family: var(--vp-font-family-mono);
  font-size: 0.74rem;
  color: var(--fs-muted);
}

.dr-text {
  font-size: 0.86rem;
  color: var(--fs-silver);
}

@media (max-width: 768px) {
  .hero-stage {
    padding-top: 84px;
    padding-bottom: 28px;
  }
  .hero-status {
    font-size: 0.62rem;
    letter-spacing: 0.08em;
    max-width: 100%;
    text-align: center;
  }
  .depth-tabs {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .depth-readout {
    flex-direction: column;
    gap: 4px;
  }
}
</style>
