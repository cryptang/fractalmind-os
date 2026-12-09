<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRoute, withBase } from 'vitepress'
import { useSiteLang } from '../composables/useSiteLang'
import { SITE_CONTENT } from '../data/siteContent'
import FractalLogo from './FractalLogo.vue'

const route = useRoute()
const { lang, initSiteLang, setLang } = useSiteLang()
const content = computed(() => SITE_CONTENT[lang.value].nav)

const scrolled = ref(false)
const mobileOpen = ref(false)

function isActive(href: string) {
  const target = withBase(href)
  return route.path === target || route.path === `${target}.html`
}

function handleScroll() {
  if (typeof window === 'undefined') return
  scrolled.value = window.scrollY > 24
}

onMounted(() => {
  initSiteLang()
  handleScroll()
  window.addEventListener('scroll', handleScroll, { passive: true })
})

onUnmounted(() => {
  if (typeof window !== 'undefined') {
    window.removeEventListener('scroll', handleScroll)
  }
})
</script>

<template>
  <header class="fs-nav" :class="{ scrolled, open: mobileOpen }">
    <div class="fs-nav-inner">
      <!-- Brand Mark -->
      <a :href="withBase('/')" class="fs-brand" @click="mobileOpen = false">
        <FractalLogo :size="24" id-prefix="fs-nav-logo" />
        <span class="fs-brand-name">FractalMind</span>
      </a>

      <!-- Minimal Center Links -->
      <nav class="fs-nav-links" aria-label="Primary">
        <a
          v-for="item in content.links"
          :key="item.href"
          :href="item.external ? item.href : withBase(item.href)"
          :target="item.external ? '_blank' : undefined"
          :rel="item.external ? 'noopener' : undefined"
          class="fs-nav-link"
          :class="{ active: !item.external && isActive(item.href) }"
        >
          <span>{{ item.label }}</span>
          <svg
            v-if="item.external"
            width="11"
            height="11"
            viewBox="0 0 12 12"
            fill="none"
            stroke="currentColor"
            stroke-width="1.3"
            aria-hidden="true"
          >
            <path d="M4 2.5h5.5V8M9.5 2.5L3 9" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </a>
      </nav>

      <!-- Right Controls -->
      <div class="fs-nav-actions">
        <div class="fs-lang-switch" role="group" aria-label="Language">
          <button
            type="button"
            class="fs-lang-opt"
            :class="{ active: lang === 'en' }"
            :aria-pressed="lang === 'en'"
            @click="setLang('en')"
          >
            EN
          </button>
          <span class="fs-lang-sep" aria-hidden="true">/</span>
          <button
            type="button"
            class="fs-lang-opt"
            :class="{ active: lang === 'zh' }"
            :aria-pressed="lang === 'zh'"
            @click="setLang('zh')"
          >
            中文
          </button>
        </div>

        <a :href="withBase('/guide/quick-start')" class="fs-nav-cta">
          {{ content.cta }}
        </a>

        <button
          type="button"
          class="fs-menu-btn"
          :aria-expanded="mobileOpen"
          aria-label="Menu"
          @click="mobileOpen = !mobileOpen"
        >
          <span class="menu-line" :class="{ open: mobileOpen }"></span>
          <span class="menu-line" :class="{ open: mobileOpen }"></span>
        </button>
      </div>
    </div>

    <!-- Mobile Full-Width Drawer -->
    <div v-if="mobileOpen" class="fs-mobile-drawer">
      <nav class="fs-mobile-links" aria-label="Mobile navigation">
        <a
          v-for="item in content.links"
          :key="item.href"
          :href="item.external ? item.href : withBase(item.href)"
          :target="item.external ? '_blank' : undefined"
          :rel="item.external ? 'noopener' : undefined"
          class="fs-mobile-link"
          @click="mobileOpen = false"
        >
          <span>{{ item.label }}</span>
          <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" aria-hidden="true">
            <path d="M4 8h8M8.5 4.5L12 8l-3.5 3.5" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </a>
        <a :href="withBase('/guide/quick-start')" class="fs-pill fs-pill-white fs-mobile-cta" @click="mobileOpen = false">
          {{ content.cta }}
        </a>
      </nav>
    </div>
  </header>
</template>

<style scoped>
.fs-nav {
  position: fixed;
  top: 0;
  left: 0;
  right: 0;
  z-index: 60;
  border-bottom: 1px solid transparent;
  transition:
    background-color 0.28s ease,
    border-color 0.28s ease,
    backdrop-filter 0.28s ease;
}

.fs-nav.scrolled,
.fs-nav.open {
  background: rgba(5, 5, 7, 0.78);
  backdrop-filter: blur(20px);
  -webkit-backdrop-filter: blur(20px);
  border-bottom-color: var(--fs-hairline);
}

.fs-nav-inner {
  max-width: 1200px;
  margin: 0 auto;
  height: 64px;
  padding: 0 32px;
  display: grid;
  grid-template-columns: 1fr auto 1fr;
  align-items: center;
  gap: 16px;
}

.fs-brand {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  justify-self: start;
  color: var(--fs-ink);
}

.fs-brand-name {
  font-size: 0.95rem;
  font-weight: 500;
  letter-spacing: -0.02em;
}

.fs-nav-links {
  display: inline-flex;
  align-items: center;
  gap: 28px;
}

.fs-nav-link {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 0.85rem;
  font-weight: 400;
  color: var(--fs-silver);
  transition: color 0.18s ease;
}

.fs-nav-link:hover,
.fs-nav-link.active {
  color: var(--fs-ink);
}

.fs-nav-actions {
  display: inline-flex;
  align-items: center;
  gap: 16px;
  justify-self: end;
}

.fs-lang-switch {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-family: var(--vp-font-family-mono);
  font-size: 0.74rem;
}

.fs-lang-opt {
  border: 0;
  background: transparent;
  padding: 4px 5px;
  color: var(--fs-muted);
  cursor: pointer;
  transition: color 0.16s ease;
}

.fs-lang-opt:hover {
  color: var(--fs-silver);
}

.fs-lang-opt.active {
  color: var(--fs-ink);
  font-weight: 500;
}

.fs-lang-sep {
  color: rgba(255, 255, 255, 0.22);
  user-select: none;
}

.fs-nav-cta {
  display: inline-flex;
  align-items: center;
  height: 32px;
  padding: 0 15px;
  border-radius: 999px;
  background: var(--fs-ink);
  color: var(--fs-void);
  font-size: 0.8rem;
  font-weight: 500;
  letter-spacing: -0.01em;
  transition: transform 0.18s ease, background-color 0.18s ease;
}

.fs-nav-cta:hover {
  background: #ffffff;
  transform: translateY(-1px);
}

.fs-menu-btn {
  display: none;
  flex-direction: column;
  justify-content: center;
  align-items: center;
  gap: 5px;
  width: 34px;
  height: 34px;
  border: 1px solid var(--fs-hairline-strong);
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.04);
  cursor: pointer;
}

.menu-line {
  width: 14px;
  height: 1.3px;
  background: var(--fs-ink);
  transition: transform 0.2s ease;
}

.menu-line.open:first-child {
  transform: translateY(3px) rotate(45deg);
}

.menu-line.open:last-child {
  transform: translateY(-3px) rotate(-45deg);
}

.fs-mobile-drawer {
  border-top: 1px solid var(--fs-hairline);
  background: rgba(5, 5, 7, 0.98);
  min-height: calc(100svh - 64px);
  padding: 24px 20px 40px;
}

.fs-mobile-links {
  display: grid;
  gap: 4px;
}

.fs-mobile-link {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 13px 4px;
  font-size: 1rem;
  color: var(--fs-silver);
  border-bottom: 1px solid var(--fs-hairline);
}

.fs-mobile-link:hover {
  color: var(--fs-ink);
}

.fs-mobile-cta {
  margin-top: 18px;
  width: 100%;
}

@media (max-width: 860px) {
  .fs-nav-inner {
    grid-template-columns: auto 1fr;
    padding: 0 20px;
  }
  .fs-nav-links,
  .fs-nav-cta {
    display: none;
  }
  .fs-menu-btn {
    display: inline-flex;
  }
}
</style>
