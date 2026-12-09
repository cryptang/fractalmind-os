<script setup lang="ts">
import { computed, ref } from 'vue'
import { withBase } from 'vitepress'
import { useSiteLang } from '../composables/useSiteLang'
import { SITE_CONTENT } from '../data/siteContent'

const { lang } = useSiteLang()
const content = computed(() => SITE_CONTENT[lang.value].spatialPlanes)

const activePlaneId = ref<'application' | 'authority' | 'execution'>('authority')
const activePlane = computed(
  () => content.value.planes.find((p) => p.id === activePlaneId.value) || content.value.planes[1],
)
</script>

<template>
  <section class="planes-chapter">
    <div class="fs-container">
      <div class="planes-head fs-reveal">
        <span class="fs-eyebrow">{{ content.eyebrow }}</span>
        <h2 class="fs-display-title">{{ content.title }}</h2>
        <p class="fs-lead">{{ content.subtitle }}</p>
      </div>

      <div class="planes-stage fs-reveal">
        <!-- Left: Interactive 3D Isometric Glass Stack -->
        <div class="isometric-arena" role="group" :aria-label="content.title">
          <div class="iso-stack">
            <button
              v-for="plane in content.planes"
              :key="plane.id"
              type="button"
              class="iso-slab"
              :class="[`slab-${plane.id}`, { active: activePlaneId === plane.id }]"
              :aria-pressed="activePlaneId === plane.id"
              @click="activePlaneId = plane.id"
            >
              <span class="slab-grid" aria-hidden="true"></span>
              <span class="slab-header">
                <span class="slab-index">{{ plane.index }}</span>
                <span class="slab-name">{{ plane.title }}</span>
              </span>
              <span class="slab-sub">{{ plane.subtitle }}</span>
            </button>

            <!-- Vertical Optical Light Conduit -->
            <div class="iso-beam" aria-hidden="true"></div>
          </div>
        </div>

        <!-- Right: Pure Editorial Architectural Readout (zero outer boxes) -->
        <div class="planes-readout">
          <span class="readout-code">{{ activePlane.code }}</span>
          <h3 class="readout-title">{{ activePlane.title }}</h3>
          <p class="readout-thesis">{{ activePlane.thesis }}</p>

          <div class="readout-block">
            <span class="rb-label">{{ content.guaranteesLabel }}</span>
            <ul class="rb-list">
              <li v-for="item in activePlane.guarantees" :key="item">
                <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true">
                  <path d="M3.5 8.5l3 3 6-6.5" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
                <span>{{ item }}</span>
              </li>
            </ul>
          </div>

          <div class="readout-boundary">
            <span class="rb-label rb-label-boundary">{{ content.boundaryLabel }}</span>
            <p>{{ activePlane.boundary }}</p>
          </div>

          <div class="readout-links">
            <a :href="withBase('/architecture/overview')" class="fs-pill fs-pill-glass readout-link">
              <span>{{ content.overviewCta }}</span>
              <svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true">
                <path d="M3.5 8h9M8.5 4l4 4-4 4" stroke-linecap="round" stroke-linejoin="round" />
              </svg>
            </a>
            <a :href="withBase('/architecture/deployment')" class="readout-text-link">
              {{ content.deploymentCta }} →
            </a>
          </div>
        </div>
      </div>

      <!-- Canonical Data Placement Ledger -->
      <div class="placement-ledger fs-reveal">
        <div class="pl-header">
          <span class="pl-title">{{ content.placementTitle }}</span>
          <span class="pl-col">{{ content.onChainCol }}</span>
          <span class="pl-col">{{ content.offChainCol }}</span>
        </div>
        <div v-for="(row, idx) in content.placementRows" :key="idx" class="pl-row">
          <span class="pl-idx">0{{ idx + 1 }}</span>
          <span class="pl-cell-on">{{ row.onChain }}</span>
          <span class="pl-cell-off">{{ row.offChain }}</span>
        </div>
      </div>

      <blockquote class="axiom-quote fs-reveal">
        {{ content.axiom }}
      </blockquote>
    </div>
  </section>
</template>

<style scoped>
.planes-chapter {
  padding: 152px 0;
  background: var(--fs-void);
  border-bottom: 1px solid var(--fs-hairline);
}

.planes-head {
  margin-bottom: 64px;
}

.planes-stage {
  display: grid;
  grid-template-columns: minmax(0, 1.05fr) minmax(0, 1fr);
  gap: 56px;
  align-items: center;
  margin-bottom: 84px;
}

/* 3D Isometric Glass Arena */
.isometric-arena {
  position: relative;
  min-height: 490px;
  display: flex;
  align-items: center;
  justify-content: center;
}

.iso-stack {
  position: relative;
  width: 360px;
  height: 440px;
}

.iso-beam {
  position: absolute;
  left: 50%;
  top: 44px;
  bottom: 44px;
  width: 1px;
  background: linear-gradient(180deg, rgba(255, 255, 255, 0) 0%, rgba(125, 211, 252, 0.45) 50%, rgba(255, 255, 255, 0) 100%);
  transform: translateX(-50%);
  pointer-events: none;
  z-index: 0;
}

.iso-slab {
  position: absolute;
  left: 50%;
  width: 316px;
  height: 144px;
  margin-left: -158px;
  padding: 16px 20px;
  border-radius: 16px;
  border: 1px solid rgba(255, 255, 255, 0.14);
  background: linear-gradient(135deg, rgba(255, 255, 255, 0.085) 0%, rgba(255, 255, 255, 0.025) 100%);
  backdrop-filter: blur(16px);
  -webkit-backdrop-filter: blur(16px);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.22),
    0 24px 48px rgba(0, 0, 0, 0.65);
  text-align: left;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  overflow: hidden;
  transform: perspective(1050px) rotateX(46deg) rotateZ(-22deg);
  transition:
    transform 0.38s cubic-bezier(0.22, 1, 0.36, 1),
    border-color 0.28s ease,
    background 0.28s ease,
    box-shadow 0.28s ease;
}

.slab-grid {
  position: absolute;
  inset: 0;
  background-image:
    linear-gradient(to right, rgba(255, 255, 255, 0.035) 1px, transparent 1px),
    linear-gradient(to bottom, rgba(255, 255, 255, 0.035) 1px, transparent 1px);
  background-size: 24px 24px;
  pointer-events: none;
}

.slab-application {
  top: 0;
  z-index: 3;
}

.slab-authority {
  top: 132px;
  z-index: 2;
}

.slab-execution {
  top: 264px;
  z-index: 1;
}

.iso-slab:hover {
  border-color: rgba(255, 255, 255, 0.32);
  transform: perspective(1050px) rotateX(46deg) rotateZ(-22deg) translateY(-4px);
}

.iso-slab.active {
  transform: perspective(1050px) rotateX(46deg) rotateZ(-22deg) translateY(-10px);
  border-color: var(--fs-ice);
  background: linear-gradient(135deg, rgba(125, 211, 252, 0.14) 0%, rgba(255, 255, 255, 0.05) 100%);
  box-shadow:
    inset 0 1px 0 rgba(186, 230, 253, 0.48),
    0 28px 64px rgba(0, 0, 0, 0.8);
}

.slab-header {
  position: relative;
  display: flex;
  align-items: center;
  gap: 10px;
}

.slab-index {
  font-family: var(--vp-font-family-mono);
  font-size: 0.72rem;
  color: var(--fs-silver);
}

.iso-slab.active .slab-index {
  color: var(--fs-ice);
}

.slab-name {
  font-size: 1rem;
  font-weight: 500;
  color: #ffffff;
}

.slab-sub {
  position: relative;
  font-family: var(--vp-font-family-mono);
  font-size: 0.7rem;
  color: var(--fs-silver);
}

/* Open Editorial Readout */
.readout-code {
  display: block;
  font-family: var(--vp-font-family-mono);
  font-size: 0.72rem;
  letter-spacing: 0.1em;
  color: var(--fs-ice);
  margin-bottom: 10px;
}

.readout-title {
  font-size: clamp(1.6rem, 2.6vw, 2.2rem);
  font-weight: 500;
  letter-spacing: -0.03em;
  color: #ffffff;
  margin-bottom: 14px;
}

.readout-thesis {
  margin: 0 0 28px;
  font-size: 1rem;
  line-height: 1.65;
  color: var(--fs-silver);
}

.readout-block {
  margin-bottom: 24px;
}

.rb-label {
  display: block;
  font-family: var(--vp-font-family-mono);
  font-size: 0.68rem;
  letter-spacing: 0.1em;
  color: var(--fs-muted);
  margin-bottom: 10px;
}

.rb-label-boundary {
  color: var(--fs-ice);
}

.rb-list {
  margin: 0;
  padding: 0;
  list-style: none;
  display: grid;
  gap: 10px;
}

.rb-list li {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  font-size: 0.92rem;
  line-height: 1.5;
  color: var(--fs-ink);
}

.rb-list li svg {
  flex-shrink: 0;
  margin-top: 3px;
  color: var(--fs-silver);
}

.readout-boundary {
  border-top: 1px solid var(--fs-hairline);
  padding-top: 18px;
  margin-bottom: 28px;
}

.readout-boundary p {
  margin: 0;
  font-size: 0.92rem;
  line-height: 1.55;
  color: var(--fs-silver);
}

.readout-links {
  display: flex;
  align-items: center;
  gap: 20px;
  flex-wrap: wrap;
}

.readout-link {
  height: 38px;
  padding: 0 18px;
  font-size: 0.84rem;
}

.readout-text-link {
  font-size: 0.86rem;
  color: var(--fs-silver);
  transition: color 0.16s ease;
}

.readout-text-link:hover {
  color: #ffffff;
}

/* Canonical Placement Ledger */
.placement-ledger {
  border-top: 1px solid var(--fs-hairline);
  margin-bottom: 56px;
}

.pl-header,
.pl-row {
  display: grid;
  grid-template-columns: 180px repeat(2, minmax(0, 1fr));
  gap: 24px;
  padding: 16px 0;
  border-bottom: 1px solid var(--fs-hairline);
  align-items: baseline;
}

.pl-title {
  font-family: var(--vp-font-family-mono);
  font-size: 0.72rem;
  letter-spacing: 0.08em;
  text-transform: uppercase;
  color: var(--fs-muted);
}

.pl-col {
  font-family: var(--vp-font-family-mono);
  font-size: 0.74rem;
  font-weight: 500;
  color: var(--fs-silver);
}

.pl-idx {
  font-family: var(--vp-font-family-mono);
  font-size: 0.74rem;
  color: var(--fs-muted);
}

.pl-cell-on {
  font-size: 0.92rem;
  color: #ffffff;
}

.pl-cell-off {
  font-size: 0.92rem;
  color: var(--fs-silver);
}

.axiom-quote {
  margin: 0 auto;
  max-width: 780px;
  text-align: center;
  font-size: clamp(1.1rem, 1.8vw, 1.45rem);
  font-weight: 400;
  line-height: 1.5;
  letter-spacing: -0.02em;
  color: var(--fs-silver);
  border: 0;
  padding: 0;
}

@media (max-width: 960px) {
  .planes-chapter {
    padding: 96px 0;
  }
  .planes-stage {
    grid-template-columns: 1fr;
    gap: 36px;
  }
  .isometric-arena {
    min-height: auto;
    perspective: none;
  }
  .iso-stack {
    width: 100%;
    height: auto;
    display: grid;
    gap: 10px;
  }
  .iso-beam {
    display: none;
  }
  .iso-slab {
    position: relative;
    left: auto;
    top: auto;
    width: 100%;
    height: auto;
    min-height: 92px;
    margin-left: 0;
    transform: none !important;
  }
  .pl-header,
  .pl-row {
    grid-template-columns: 1fr;
    gap: 6px;
  }
}
</style>
