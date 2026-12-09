<script setup lang="ts">
import { computed } from 'vue'
import { useSiteLang } from '../composables/useSiteLang'
import { SITE_CONTENT } from '../data/siteContent'

const { lang } = useSiteLang()
const content = computed(() => SITE_CONTENT[lang.value].manifesto)
</script>

<template>
  <section class="manifesto-chapter">
    <div class="fs-container">
      <p class="manifesto-statement fs-reveal">
        <span
          v-for="(seg, idx) in content.segments"
          :key="idx"
          :class="seg.highlight ? 'seg-bright' : 'seg-muted'"
        >{{ seg.text }}</span>
      </p>

      <div class="metrics-ledger fs-reveal">
        <div v-for="m in content.metrics" :key="m.label" class="metric-cell">
          <div class="metric-val">{{ m.value }}</div>
          <div class="metric-lbl">{{ m.label }}</div>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.manifesto-chapter {
  padding: 156px 0;
  background: var(--fs-void);
  border-bottom: 1px solid var(--fs-hairline);
}

.manifesto-statement {
  max-width: 960px;
  margin: 0 0 84px;
  font-size: clamp(1.7rem, 3.3vw, 2.85rem);
  font-weight: 400;
  line-height: 1.32;
  letter-spacing: -0.03em;
}

.seg-muted {
  color: var(--fs-muted);
}

.seg-bright {
  color: var(--fs-ink);
  font-weight: 500;
}

.metrics-ledger {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  border-top: 1px solid var(--fs-hairline);
  padding-top: 36px;
  gap: 28px;
}

.metric-val {
  font-size: clamp(2rem, 3.2vw, 2.8rem);
  font-weight: 500;
  letter-spacing: -0.04em;
  color: #ffffff;
  line-height: 1.1;
  margin-bottom: 8px;
}

.metric-lbl {
  font-size: 0.86rem;
  line-height: 1.5;
  color: var(--fs-silver);
}

@media (max-width: 860px) {
  .manifesto-chapter {
    padding: 96px 0;
  }
  .manifesto-statement {
    margin-bottom: 56px;
  }
  .metrics-ledger {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 28px 20px;
  }
}

@media (max-width: 480px) {
  .metrics-ledger {
    grid-template-columns: 1fr;
  }
}
</style>
