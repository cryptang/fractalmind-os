<script setup lang="ts">
import { computed, onUnmounted, ref } from 'vue'
import { useSiteLang } from '../composables/useSiteLang'
import { SITE_CONTENT } from '../data/siteContent'
import FractalLogo from './FractalLogo.vue'

const { lang } = useSiteLang()
const content = computed(() => SITE_CONTENT[lang.value].appShowcase)

const activeTab = ref<'intent' | 'org' | 'mesh'>('intent')
const signState = ref<'idle' | 'verifying' | 'verified'>('idle')
const verifiedStep = ref(-1)
const selectedRuntimeId = ref('claude')
const timers: number[] = []

function clearTimers() {
  while (timers.length) {
    const id = timers.pop()
    if (id !== undefined && typeof window !== 'undefined') {
      window.clearTimeout(id)
    }
  }
}

function triggerVerifySequence() {
  if (signState.value === 'verifying' || typeof window === 'undefined') return
  if (signState.value === 'verified') {
    signState.value = 'idle'
    verifiedStep.value = -1
    return
  }
  clearTimers()
  signState.value = 'verifying'
  verifiedStep.value = 0

  timers.push(
    window.setTimeout(() => {
      verifiedStep.value = 1
    }, 520),
  )
  timers.push(
    window.setTimeout(() => {
      verifiedStep.value = 2
    }, 1040),
  )
  timers.push(
    window.setTimeout(() => {
      signState.value = 'verified'
    }, 1460),
  )
}

function selectSidebar(idx: number) {
  if (idx === 0) activeTab.value = 'intent'
  else if (idx === 1 || idx === 2) activeTab.value = 'org'
  else activeTab.value = 'mesh'
}

function isSidebarActive(idx: number) {
  if (activeTab.value === 'intent') return idx === 0
  if (activeTab.value === 'org') return idx === 1
  return idx === 3
}

onUnmounted(() => {
  clearTimers()
})
</script>

<template>
  <section class="showcase-chapter">
    <div class="fs-container">
      <div class="showcase-head fs-reveal">
        <span class="fs-eyebrow">{{ content.eyebrow }}</span>
        <h2 class="fs-display-title">{{ content.title }}</h2>
        <p class="fs-lead">{{ content.subtitle }}</p>
      </div>

      <!-- Studio-Lit macOS Product Frame -->
      <div class="studio-stage fs-reveal">
        <div class="studio-ambient-light" aria-hidden="true"></div>

        <div class="macos-window">
          <!-- Window Titlebar -->
          <div class="win-titlebar">
            <div class="traffic-lights" aria-hidden="true">
              <span></span><span></span><span></span>
            </div>
            <div class="win-title">
              <FractalLogo :size="14" id-prefix="app-win-logo" />
              <span>{{ content.windowTitle }}</span>
            </div>
            <div class="win-network-pill">
              <span class="net-dot" aria-hidden="true"></span>
              <span>Sui gRPC</span>
            </div>
          </div>

          <!-- App Workspace Grid -->
          <div class="win-workspace">
            <!-- Left App Sidebar -->
            <aside class="win-sidebar" aria-label="App views">
              <button
                v-for="(item, idx) in content.sidebarItems"
                :key="item"
                type="button"
                class="side-item"
                :class="{ active: isSidebarActive(idx) }"
                @click="selectSidebar(idx)"
              >
                <span class="side-dot" aria-hidden="true"></span>
                <span>{{ item }}</span>
              </button>
            </aside>

            <!-- Main Content Pane -->
            <div class="win-main">
              <!-- Tab 1: DeviceVault & Signed Intent -->
              <div v-if="activeTab === 'intent'" class="intent-sheet">
                <div class="sheet-top">
                  <div>
                    <span class="sheet-kicker">{{ content.intentView.orgLabel }} · SULABS</span>
                    <h3>{{ content.intentView.title }}</h3>
                  </div>
                  <span class="sheet-host">{{ content.intentView.hostLabel }}: mac-studio-01</span>
                </div>

                <div class="sheet-specs">
                  <div class="spec-row">
                    <span>{{ content.intentView.capabilityLabel }}</span>
                    <code>{{ content.intentView.capabilityValue }}</code>
                  </div>
                  <div class="spec-row">
                    <span>{{ content.intentView.budgetLabel }}</span>
                    <span>{{ content.intentView.budgetValue }}</span>
                  </div>
                  <div class="spec-row">
                    <span>{{ content.intentView.stopLabel }}</span>
                    <span>{{ content.intentView.stopValue }}</span>
                  </div>
                  <div class="spec-row">
                    <span>{{ content.intentView.vaultLabel }}</span>
                    <span class="spec-ok">{{ content.intentView.vaultValue }}</span>
                  </div>
                </div>

                <div class="sheet-trace">
                  <div
                    v-for="(step, idx) in content.intentView.steps"
                    :key="step.label"
                    class="trace-row"
                    :class="{
                      active: signState === 'verifying' && verifiedStep === idx,
                      done: signState === 'verified' || (signState === 'verifying' && verifiedStep > idx),
                    }"
                  >
                    <span class="trace-mark" aria-hidden="true">
                      <svg v-if="signState === 'verified' || (signState === 'verifying' && verifiedStep > idx)" width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8">
                        <path d="M3.5 8.5l3 3 6-6.5" stroke-linecap="round" stroke-linejoin="round" />
                      </svg>
                      <span v-else class="trace-circle"></span>
                    </span>
                    <span class="trace-label">{{ step.label }}</span>
                    <span class="trace-detail">{{ step.detail }}</span>
                  </div>
                </div>

                <div class="sheet-actions">
                  <button
                    type="button"
                    class="fs-pill fs-pill-white sheet-btn"
                    :disabled="signState === 'verifying'"
                    @click="triggerVerifySequence"
                  >
                    <span v-if="signState === 'idle'">{{ content.intentView.signBtn }}</span>
                    <span v-else-if="signState === 'verifying'">{{ content.intentView.verifyingBtn }}</span>
                    <span v-else>{{ content.intentView.verifiedBtn }} · {{ content.intentView.resetBtn }}</span>
                  </button>
                </div>
              </div>

              <!-- Tab 2: Live Fractal Graph -->
              <div v-else-if="activeTab === 'org'" class="org-pane">
                <div class="pane-head">
                  <h3>{{ content.orgView.title }}</h3>
                  <p>{{ content.orgView.subtitle }}</p>
                </div>

                <div class="org-tree">
                  <div class="tree-node tree-root">
                    <div class="node-badge">L2 · ORG</div>
                    <div>
                      <strong>{{ content.orgView.rootName }}</strong>
                      <span>{{ content.orgView.rootMeta }}</span>
                    </div>
                  </div>

                  <div class="tree-branch">
                    <div class="tree-node tree-child">
                      <div class="node-badge">L2 · SUB-ORG</div>
                      <div>
                        <strong>{{ content.orgView.childName }}</strong>
                        <span>{{ content.orgView.childMeta }}</span>
                      </div>
                    </div>

                    <div class="tree-agents">
                      <div v-for="ag in content.orgView.agents" :key="ag.name" class="agent-row">
                        <div class="ag-name">
                          <span class="ag-dot" aria-hidden="true"></span>
                          <strong>{{ ag.name }}</strong>
                        </div>
                        <span class="ag-runtime">{{ ag.runtime }}</span>
                        <span class="ag-status">{{ ag.status }}</span>
                      </div>
                    </div>
                  </div>
                </div>
              </div>

              <!-- Tab 3: Host & Channel Mesh -->
              <div v-else class="mesh-pane">
                <div class="pane-head">
                  <h3>{{ content.meshView.title }}</h3>
                  <p>{{ content.meshView.subtitle }}</p>
                </div>

                <div class="mesh-channels-row">
                  <span class="mesh-sublabel">{{ content.meshView.channelsLabel }}</span>
                  <div class="mesh-ch-list">
                    <span v-for="ch in content.meshView.channels" :key="ch" class="ch-item">{{ ch }}</span>
                  </div>
                </div>

                <div class="mesh-gateway-line">
                  <span>{{ content.meshView.gatewayLabel }}</span>
                </div>

                <div class="mesh-runtimes-table">
                  <button
                    v-for="rt in content.meshView.runtimes"
                    :key="rt.id"
                    type="button"
                    class="rt-row"
                    :class="{ active: selectedRuntimeId === rt.id }"
                    @click="selectedRuntimeId = rt.id"
                  >
                    <strong>{{ rt.name }}</strong>
                    <span class="rt-transport">{{ rt.transport }}</span>
                    <span class="rt-stop">{{ rt.stop }}</span>
                  </button>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- Centered Minimal Segmented Switcher -->
      <div class="showcase-switcher fs-reveal" role="tablist" :aria-label="content.title">
        <button
          v-for="tab in content.tabs"
          :key="tab.id"
          type="button"
          role="tab"
          class="sw-pill"
          :class="{ active: activeTab === tab.id }"
          :aria-selected="activeTab === tab.id"
          @click="activeTab = tab.id"
        >
          {{ tab.label }}
        </button>
      </div>
    </div>
  </section>
</template>

<style scoped>
.showcase-chapter {
  padding: 152px 0;
  background: var(--fs-obsidian);
  border-bottom: 1px solid var(--fs-hairline);
}

.showcase-head {
  text-align: center;
  max-width: 820px;
  margin: 0 auto 64px;
}

.showcase-head .fs-lead {
  margin: 0 auto;
}

.studio-stage {
  position: relative;
  max-width: 1020px;
  margin: 0 auto 32px;
}

.studio-ambient-light {
  position: absolute;
  inset: -40px 8% auto;
  height: 240px;
  background: radial-gradient(ellipse at 50% 35%, rgba(255, 255, 255, 0.085), rgba(125, 211, 252, 0.03) 45%, transparent 72%);
  pointer-events: none;
  z-index: 0;
}

.macos-window {
  position: relative;
  z-index: 1;
  border-radius: 18px;
  background: #09090d;
  border: 1px solid var(--fs-hairline-strong);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.14),
    0 40px 100px rgba(0, 0, 0, 0.85);
  overflow: hidden;
}

.win-titlebar {
  display: grid;
  grid-template-columns: 1fr auto 1fr;
  align-items: center;
  gap: 12px;
  height: 44px;
  padding: 0 18px;
  background: rgba(255, 255, 255, 0.025);
  border-bottom: 1px solid var(--fs-hairline);
}

.traffic-lights {
  display: inline-flex;
  gap: 7px;
}

.traffic-lights span {
  width: 10px;
  height: 10px;
  border-radius: 50%;
  background: rgba(255, 255, 255, 0.14);
}

.win-title {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 0.78rem;
  font-weight: 500;
  color: var(--fs-silver);
  min-width: 0;
  max-width: 100%;
}

.win-title svg {
  flex-shrink: 0;
}

.win-title span {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.win-network-pill {
  justify-self: end;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-family: var(--vp-font-family-mono);
  font-size: 0.68rem;
  color: var(--fs-silver);
}

.net-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--fs-ok);
}

.win-workspace {
  display: grid;
  grid-template-columns: 205px minmax(0, 1fr);
  min-height: 440px;
}

.win-sidebar {
  border-right: 1px solid var(--fs-hairline);
  background: rgba(255, 255, 255, 0.015);
  padding: 18px 12px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.side-item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 9px 12px;
  border-radius: 8px;
  border: 0;
  background: transparent;
  color: var(--fs-muted);
  font-size: 0.83rem;
  font-weight: 500;
  text-align: left;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.side-item:hover {
  color: var(--fs-silver);
  background: rgba(255, 255, 255, 0.03);
}

.side-item.active {
  background: rgba(255, 255, 255, 0.07);
  color: var(--fs-ink);
}

.side-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: currentColor;
  opacity: 0.55;
}

.side-item.active .side-dot {
  background: var(--fs-ice);
  opacity: 1;
}

.win-main {
  padding: 28px 32px;
  display: flex;
  flex-direction: column;
  justify-content: center;
}

/* Tab 1: Intent Sheet */
.sheet-top {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 16px;
  flex-wrap: wrap;
  padding-bottom: 20px;
  border-bottom: 1px solid var(--fs-hairline);
  margin-bottom: 20px;
}

.sheet-kicker {
  display: block;
  font-family: var(--vp-font-family-mono);
  font-size: 0.68rem;
  letter-spacing: 0.1em;
  color: var(--fs-muted);
  margin-bottom: 6px;
}

.sheet-top h3 {
  font-size: 1.25rem;
  font-weight: 500;
  color: #ffffff;
}

.sheet-host {
  font-family: var(--vp-font-family-mono);
  font-size: 0.74rem;
  color: var(--fs-silver);
}

.sheet-specs {
  display: grid;
  gap: 10px;
  margin-bottom: 22px;
}

.spec-row {
  display: flex;
  justify-content: space-between;
  align-items: baseline;
  gap: 16px;
  flex-wrap: wrap;
  font-size: 0.84rem;
  padding-bottom: 8px;
  border-bottom: 1px solid rgba(255, 255, 255, 0.04);
}

.spec-row > span:first-child {
  color: var(--fs-muted);
}

.spec-row code {
  font-family: var(--vp-font-family-mono);
  font-size: 0.78rem;
  color: var(--fs-ice);
  background: transparent;
}

.spec-ok {
  color: var(--fs-ok);
  font-size: 0.82rem;
}

.sheet-trace {
  display: grid;
  gap: 8px;
  margin-bottom: 24px;
  padding: 14px 16px;
  border-radius: 12px;
  background: rgba(255, 255, 255, 0.025);
  border: 1px solid var(--fs-hairline);
}

.trace-row {
  display: grid;
  grid-template-columns: 18px 180px minmax(0, 1fr);
  align-items: center;
  gap: 10px;
  font-size: 0.8rem;
  color: var(--fs-muted);
  transition: color 0.2s ease;
}

.trace-row.active {
  color: var(--fs-ice);
}

.trace-row.done {
  color: var(--fs-ink);
}

.trace-mark {
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--fs-ok);
}

.trace-circle {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
  opacity: 0.55;
}

.trace-label {
  font-family: var(--vp-font-family-mono);
  font-size: 0.74rem;
}

.trace-detail {
  font-size: 0.78rem;
  color: var(--fs-silver);
}

.sheet-actions {
  display: flex;
  align-items: center;
}

.sheet-btn {
  height: 38px;
  padding: 0 18px;
  font-size: 0.84rem;
}

.sheet-btn:disabled {
  opacity: 0.7;
  cursor: wait;
}

/* Tab 2 & 3 Shared Pane Header */
.pane-head {
  margin-bottom: 22px;
}

.pane-head h3 {
  font-size: 1.2rem;
  font-weight: 500;
  color: #ffffff;
  margin-bottom: 4px;
}

.pane-head p {
  margin: 0;
  font-size: 0.86rem;
  color: var(--fs-silver);
}

/* Tab 2: Org Tree */
.org-tree {
  display: grid;
  gap: 16px;
}

.tree-node {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 14px 16px;
  border-radius: 12px;
  background: rgba(255, 255, 255, 0.03);
  border: 1px solid var(--fs-hairline);
}

.tree-node strong {
  display: block;
  font-size: 0.96rem;
  color: #ffffff;
  font-weight: 500;
}

.tree-node span {
  font-family: var(--vp-font-family-mono);
  font-size: 0.74rem;
  color: var(--fs-silver);
}

.node-badge {
  font-family: var(--vp-font-family-mono);
  font-size: 0.68rem;
  color: var(--fs-ice);
  padding: 4px 8px;
  border-radius: 6px;
  background: var(--fs-ice-soft);
  flex-shrink: 0;
}

.tree-branch {
  margin-left: 22px;
  padding-left: 20px;
  border-left: 1px solid var(--fs-hairline-strong);
  display: grid;
  gap: 12px;
}

.tree-agents {
  display: grid;
  border-top: 1px solid var(--fs-hairline);
}

.agent-row {
  display: grid;
  grid-template-columns: 160px minmax(0, 1fr) auto;
  align-items: center;
  gap: 12px;
  padding: 11px 4px;
  border-bottom: 1px solid var(--fs-hairline);
}

.ag-name {
  display: flex;
  align-items: center;
  gap: 8px;
}

.ag-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--fs-ok);
}

.ag-name strong {
  font-size: 0.88rem;
  font-weight: 500;
  color: var(--fs-ink);
}

.ag-runtime {
  font-family: var(--vp-font-family-mono);
  font-size: 0.75rem;
  color: var(--fs-muted);
}

.ag-status {
  font-family: var(--vp-font-family-mono);
  font-size: 0.72rem;
  color: var(--fs-ok);
}

/* Tab 3: Mesh */
.mesh-channels-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}

.mesh-sublabel {
  font-family: var(--vp-font-family-mono);
  font-size: 0.72rem;
  color: var(--fs-muted);
}

.mesh-ch-list {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.ch-item {
  font-size: 0.76rem;
  color: var(--fs-silver);
  padding: 3px 9px;
  border-radius: 999px;
  border: 1px solid var(--fs-hairline);
}

.mesh-gateway-line {
  padding: 9px 14px;
  border-radius: 9px;
  background: rgba(125, 211, 252, 0.06);
  border: 1px solid rgba(125, 211, 252, 0.22);
  font-family: var(--vp-font-family-mono);
  font-size: 0.75rem;
  color: var(--fs-ice);
  margin-bottom: 14px;
}

.mesh-runtimes-table {
  border-top: 1px solid var(--fs-hairline);
}

.rt-row {
  width: 100%;
  display: grid;
  grid-template-columns: 165px minmax(0, 1fr) auto;
  align-items: center;
  gap: 12px;
  padding: 10px 8px;
  border: 0;
  border-bottom: 1px solid var(--fs-hairline);
  background: transparent;
  text-align: left;
  cursor: pointer;
  transition: background-color 0.15s ease;
}

.rt-row:hover,
.rt-row.active {
  background: rgba(255, 255, 255, 0.04);
}

.rt-row strong {
  font-size: 0.85rem;
  font-weight: 500;
  color: var(--fs-ink);
}

.rt-transport {
  font-family: var(--vp-font-family-mono);
  font-size: 0.74rem;
  color: var(--fs-silver);
}

.rt-stop {
  font-family: var(--vp-font-family-mono);
  font-size: 0.72rem;
  color: var(--fs-muted);
}

.rt-row.active .rt-stop {
  color: var(--fs-ice);
}

/* Switcher Pill Bar below Product Window */
.showcase-switcher {
  display: flex;
  justify-content: center;
  gap: 8px;
  flex-wrap: wrap;
}

.sw-pill {
  height: 38px;
  padding: 0 18px;
  border-radius: 999px;
  border: 1px solid var(--fs-hairline);
  background: rgba(255, 255, 255, 0.02);
  color: var(--fs-silver);
  font-size: 0.84rem;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.18s ease;
}

.sw-pill:hover {
  color: var(--fs-ink);
  border-color: var(--fs-hairline-strong);
}

.sw-pill.active {
  background: var(--fs-ink);
  color: var(--fs-void);
  border-color: var(--fs-ink);
}

@media (max-width: 860px) {
  .showcase-chapter {
    padding: 96px 0;
  }
  .win-workspace {
    grid-template-columns: 1fr;
  }
  .win-sidebar {
    flex-direction: row;
    overflow-x: auto;
    border-right: 0;
    border-bottom: 1px solid var(--fs-hairline);
    padding: 10px 12px;
  }
  .side-item {
    white-space: nowrap;
  }
  .win-main {
    padding: 22px 18px;
  }
  .trace-row {
    grid-template-columns: 16px minmax(0, 1fr);
    gap: 4px 10px;
  }
  .trace-detail {
    grid-column: 2;
  }
  .agent-row,
  .rt-row {
    grid-template-columns: 1fr;
    gap: 4px;
  }
}

@media (max-width: 540px) {
  .win-titlebar {
    grid-template-columns: auto minmax(0, 1fr);
    gap: 14px;
  }
  .win-network-pill {
    display: none;
  }
}
</style>
