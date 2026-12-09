<script setup lang="ts">
import { computed } from 'vue'
import { withBase } from 'vitepress'
import { useSiteLang } from '../composables/useSiteLang'
import { SITE_CONTENT } from '../data/siteContent'
import FractalLogo from './FractalLogo.vue'

const { lang } = useSiteLang()
const content = computed(() => SITE_CONTENT[lang.value].footer)
</script>

<template>
  <footer class="flagship-footer">
    <!-- Closing Horizon Callout -->
    <div class="horizon-band">
      <div class="horizon-arc" aria-hidden="true"></div>
      <div class="fs-container horizon-inner fs-reveal">
        <span class="fs-eyebrow">{{ content.eyebrow }}</span>
        <h2 class="horizon-title">{{ content.title }}</h2>
        <p class="horizon-sub">{{ content.subtitle }}</p>
        <div class="horizon-ctas">
          <a :href="withBase('/guide/quick-start')" class="fs-pill fs-pill-white">
            {{ content.ctaPrimary }}
          </a>
          <a
            href="https://github.com/fractalmind-labs/fractalmind-os"
            class="fs-pill fs-pill-glass"
            target="_blank"
            rel="noopener"
          >
            {{ content.ctaSecondary }} ↗
          </a>
        </div>
      </div>
    </div>

    <!-- Minimal Footer Ledger -->
    <div class="footer-ledger">
      <div class="fs-container">
        <div class="footer-grid">
          <div class="footer-brand">
            <div class="fb-row">
              <FractalLogo :size="24" id-prefix="fs-footer-logo" />
              <strong>FractalMind AI</strong>
            </div>
            <p>{{ content.tagline }}</p>
          </div>

          <div v-for="col in content.cols" :key="col.heading" class="footer-col">
            <h4>{{ col.heading }}</h4>
            <ul>
              <li v-for="link in col.links" :key="link.href">
                <a
                  :href="link.external ? link.href : withBase(link.href)"
                  :target="link.external ? '_blank' : undefined"
                  :rel="link.external ? 'noopener' : undefined"
                >
                  {{ link.label }}
                </a>
              </li>
            </ul>
          </div>
        </div>

        <div class="footer-legal">
          <span>{{ content.legal }}</span>
        </div>
      </div>
    </div>
  </footer>
</template>

<style scoped>
.flagship-footer {
  background: var(--fs-void);
}

.horizon-band {
  position: relative;
  padding: 156px 0 132px;
  overflow: hidden;
  border-bottom: 1px solid var(--fs-hairline);
}

.horizon-arc {
  position: absolute;
  left: 50%;
  bottom: -240px;
  width: 1100px;
  height: 440px;
  transform: translateX(-50%);
  border-radius: 50%;
  border-top: 1px solid rgba(255, 255, 255, 0.22);
  background: radial-gradient(ellipse at 50% 0%, rgba(255, 255, 255, 0.085), rgba(125, 211, 252, 0.025) 40%, transparent 70%);
  pointer-events: none;
}

.horizon-inner {
  position: relative;
  z-index: 1;
  text-align: center;
  max-width: 760px;
}

.horizon-title {
  font-size: clamp(2.4rem, 5vw, 4rem);
  font-weight: 500;
  line-height: 1.06;
  letter-spacing: -0.04em;
  background: linear-gradient(180deg, #ffffff 0%, #f5f5f7 58%, rgba(255, 255, 255, 0.62) 100%);
  -webkit-background-clip: text;
  background-clip: text;
  -webkit-text-fill-color: transparent;
  margin-bottom: 18px;
}

.horizon-sub {
  margin: 0 auto 36px;
  max-width: 540px;
  font-size: 1.04rem;
  line-height: 1.65;
  color: var(--fs-silver);
}

.horizon-ctas {
  display: flex;
  justify-content: center;
  gap: 12px;
  flex-wrap: wrap;
}

.footer-ledger {
  padding: 64px 0 40px;
  background: var(--fs-obsidian);
}

.footer-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.5fr) repeat(4, minmax(0, 1fr));
  gap: 32px;
  padding-bottom: 48px;
  border-bottom: 1px solid var(--fs-hairline);
}

.fb-row {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 12px;
}

.fb-row strong {
  font-size: 0.96rem;
  font-weight: 500;
  color: var(--fs-ink);
}

.footer-brand p {
  margin: 0;
  max-width: 260px;
  font-size: 0.84rem;
  line-height: 1.6;
  color: var(--fs-muted);
}

.footer-col h4 {
  font-family: var(--vp-font-family-mono);
  font-size: 0.7rem;
  font-weight: 500;
  letter-spacing: 0.1em;
  text-transform: uppercase;
  color: var(--fs-muted);
  margin-bottom: 14px;
}

.footer-col ul {
  margin: 0;
  padding: 0;
  list-style: none;
  display: grid;
  gap: 10px;
}

.footer-col a {
  font-size: 0.84rem;
  color: var(--fs-silver);
  transition: color 0.15s ease;
}

.footer-col a:hover {
  color: #ffffff;
}

.footer-legal {
  padding-top: 28px;
  font-family: var(--vp-font-family-mono);
  font-size: 0.72rem;
  color: var(--fs-muted);
}

@media (max-width: 960px) {
  .horizon-band {
    padding: 104px 0 92px;
  }
  .footer-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .footer-brand {
    grid-column: 1 / -1;
  }
}

@media (max-width: 540px) {
  .footer-grid {
    grid-template-columns: 1fr;
    gap: 24px;
  }
}
</style>
