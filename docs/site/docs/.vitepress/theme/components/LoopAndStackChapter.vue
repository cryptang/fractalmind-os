<script setup lang="ts">
import { computed, ref } from 'vue'
import { withBase } from 'vitepress'
import { useSiteLang } from '../composables/useSiteLang'
import { SITE_CONTENT } from '../data/siteContent'

const { lang } = useSiteLang()
const content = computed(() => SITE_CONTENT[lang.value].loopAndStack)

const activeStageIdx = ref(3) // Default 04 Governance
const activeStage = computed(() => content.value.stages[activeStageIdx.value] || content.value.stages[0])
</script>

<template>
  <section class="loop-stack-chapter">
    <div class="fs-container">
      <!-- Part A: Living 7-Stage Control Loop -->
      <div class="loop-block fs-reveal">
        <div class="block-head">
          <span class="fs-eyebrow">{{ content.loopEyebrow }}</span>
          <h2 class="fs-display-title">{{ content.loopTitle }}</h2>
          <p class="fs-lead">{{ content.loopSubtitle }}</p>
        </div>

        <div class="loop-rail" role="tablist" :aria-label="content.loopTitle">
          <button
            v-for="(stage, idx) in content.stages"
            :key="stage.num"
            type="button"
            role="tab"
            class="rail-step"
            :class="{ active: activeStageIdx === idx }"
            :aria-selected="activeStageIdx === idx"
            @click="activeStageIdx = idx"
          >
            <span class="rs-num">{{ stage.num }}</span>
            <span class="rs-name">{{ stage.name }}</span>
          </button>
        </div>

        <div class="rail-inspector" role="tabpanel">
          <div class="ri-head">
            <span class="ri-badge">{{ activeStage.num }} · {{ activeStage.name }}</span>
            <span class="ri-meta">{{ activeStage.boundary }} · {{ activeStage.owner }}</span>
          </div>
          <p class="ri-summary">{{ activeStage.summary }}</p>
          <code class="ri-trace">{{ activeStage.trace }}</code>
        </div>
      </div>

      <!-- Part B: Swiss 1px-Hairline Monorepo Index -->
      <div class="stack-block fs-reveal">
        <div class="block-head">
          <span class="fs-eyebrow">{{ content.stackEyebrow }}</span>
          <h2 class="fs-display-title">{{ content.stackTitle }}</h2>
        </div>

        <div class="stack-ledger">
          <a
            v-for="row in content.stackRows"
            :key="row.num"
            :href="withBase(row.href)"
            class="stack-row"
          >
            <span class="sr-num">{{ row.num }}</span>
            <strong class="sr-name">{{ row.name }}</strong>
            <span class="sr-surface">{{ row.surface }}</span>
            <span class="sr-summary">{{ row.summary }}</span>
            <span class="sr-arrow" aria-hidden="true">→</span>
          </a>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.loop-stack-chapter {
  padding: 152px 0;
  background: var(--fs-obsidian);
  border-bottom: 1px solid var(--fs-hairline);
}

.loop-block {
  margin-bottom: 120px;
}

.block-head {
  margin-bottom: 48px;
}

/* 7-Stage Minimalist Hairline Rail */
.loop-rail {
  display: grid;
  grid-template-columns: repeat(7, minmax(0, 1fr));
  border-top: 1px solid var(--fs-hairline);
}

.rail-step {
  position: relative;
  text-align: left;
  padding: 20px 12px 22px 0;
  border: 0;
  border-top: 2px solid transparent;
  margin-top: -1px;
  background: transparent;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 6px;
  transition: border-color 0.22s ease, opacity 0.2s ease;
}

.rail-step:hover .rs-name {
  color: var(--fs-ink);
}

.rail-step.active {
  border-top-color: #ffffff;
}

.rail-step:focus-visible {
  outline: 2px solid var(--fs-ice);
  outline-offset: 2px;
}

.rs-num {
  font-family: var(--vp-font-family-mono);
  font-size: 0.7rem;
  color: var(--fs-muted);
}

.rail-step.active .rs-num {
  color: var(--fs-ice);
}

.rs-name {
  font-size: 0.96rem;
  font-weight: 500;
  color: var(--fs-silver);
  transition: color 0.16s ease;
}

.rail-step.active .rs-name {
  color: #ffffff;
}

.rail-inspector {
  border-top: 1px solid var(--fs-hairline);
  border-bottom: 1px solid var(--fs-hairline);
  padding: 28px 0;
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 12px 32px;
  align-items: center;
}

.ri-head {
  grid-column: 1 / -1;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.ri-badge {
  font-family: var(--vp-font-family-mono);
  font-size: 0.76rem;
  font-weight: 500;
  color: var(--fs-ice);
}

.ri-meta {
  font-family: var(--vp-font-family-mono);
  font-size: 0.74rem;
  color: var(--fs-muted);
}

.ri-summary {
  margin: 0;
  font-size: 1rem;
  line-height: 1.6;
  color: var(--fs-ink);
}

.ri-trace {
  font-family: var(--vp-font-family-mono);
  font-size: 0.8rem;
  color: var(--fs-silver);
  background: rgba(255, 255, 255, 0.03);
  border: 1px solid var(--fs-hairline);
  padding: 9px 14px;
  border-radius: 8px;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

/* Swiss 1px-Hairline Stack Ledger */
.stack-ledger {
  border-top: 1px solid var(--fs-hairline);
}

.stack-row {
  display: grid;
  grid-template-columns: 44px 210px 175px minmax(0, 1fr) 24px;
  align-items: center;
  gap: 20px;
  padding: 24px 8px;
  border-bottom: 1px solid var(--fs-hairline);
  transition: background-color 0.2s ease, padding-left 0.2s ease;
}

.stack-row:hover {
  background: rgba(255, 255, 255, 0.025);
}

.stack-row:focus-visible {
  outline: 2px solid var(--fs-ice);
  outline-offset: -2px;
}

.sr-num {
  font-family: var(--vp-font-family-mono);
  font-size: 0.74rem;
  color: var(--fs-muted);
}

.sr-name {
  font-size: 1.05rem;
  font-weight: 500;
  color: #ffffff;
}

.sr-surface {
  font-family: var(--vp-font-family-mono);
  font-size: 0.76rem;
  color: var(--fs-ice);
}

.sr-summary {
  font-size: 0.92rem;
  line-height: 1.5;
  color: var(--fs-silver);
}

.sr-arrow {
  font-size: 1rem;
  color: var(--fs-muted);
  text-align: right;
  transition: transform 0.18s ease, color 0.18s ease;
}

.stack-row:hover .sr-arrow {
  color: #ffffff;
  transform: translateX(4px);
}

@media (max-width: 960px) {
  .loop-stack-chapter {
    padding: 96px 0;
  }
  .loop-block {
    margin-bottom: 84px;
  }
  .loop-rail {
    grid-template-columns: repeat(4, minmax(0, 1fr));
  }
  .rail-inspector {
    grid-template-columns: 1fr;
  }
  .stack-row {
    grid-template-columns: 38px minmax(0, 1fr) 24px;
    gap: 8px 14px;
    padding: 20px 4px;
  }
  .sr-surface {
    grid-column: 2;
  }
  .sr-summary {
    grid-column: 2;
  }
  .sr-arrow {
    grid-row: 1;
    grid-column: 3;
  }
}

@media (max-width: 540px) {
  .loop-rail {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
