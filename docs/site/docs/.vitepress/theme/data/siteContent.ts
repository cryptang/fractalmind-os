export interface NavItem {
  label: string
  href: string
  external?: boolean
}

export interface HeroDepth {
  index: number
  code: string
  label: string
  surface: string
  readout: string
}

export interface PlaneSpec {
  id: 'application' | 'authority' | 'execution'
  index: string
  code: string
  title: string
  subtitle: string
  thesis: string
  guarantees: string[]
  boundary: string
}

export interface LoopStage {
  num: string
  name: string
  boundary: string
  owner: string
  summary: string
  trace: string
}

export interface StackRow {
  num: string
  name: string
  surface: string
  summary: string
  href: string
}

export interface CodeTab {
  id: string
  label: string
  filename: string
  lang: string
  summary: string
  code: string
  docHref: string
  docLabel: string
}

export interface ChainRecord {
  label: string
  role: string
  address: string
  explorerUrl: string
}

export interface FlagshipLocale {
  nav: {
    links: NavItem[]
    cta: string
  }
  hero: {
    status: string
    titleTop: string
    titleBottom: string
    subtitle: string
    ctaPrimary: string
    ctaSecondary: string
    depthPrompt: string
    depths: HeroDepth[]
  }
  manifesto: {
    segments: { text: string; highlight?: boolean }[]
    metrics: { value: string; label: string }[]
  }
  appShowcase: {
    eyebrow: string
    title: string
    subtitle: string
    windowTitle: string
    sidebarItems: string[]
    tabs: { id: 'intent' | 'org' | 'mesh'; label: string }[]
    intentView: {
      orgLabel: string
      hostLabel: string
      title: string
      capabilityLabel: string
      capabilityValue: string
      budgetLabel: string
      budgetValue: string
      stopLabel: string
      stopValue: string
      vaultLabel: string
      vaultValue: string
      signBtn: string
      verifyingBtn: string
      verifiedBtn: string
      resetBtn: string
      steps: { label: string; detail: string }[]
    }
    orgView: {
      title: string
      subtitle: string
      rootName: string
      rootMeta: string
      childName: string
      childMeta: string
      agents: { name: string; runtime: string; status: string }[]
    }
    meshView: {
      title: string
      subtitle: string
      channelsLabel: string
      channels: string[]
      gatewayLabel: string
      runtimesLabel: string
      runtimes: { id: string; name: string; transport: string; stop: string }[]
    }
  }
  spatialPlanes: {
    eyebrow: string
    title: string
    subtitle: string
    guaranteesLabel: string
    boundaryLabel: string
    overviewCta: string
    deploymentCta: string
    planes: PlaneSpec[]
    placementTitle: string
    onChainCol: string
    offChainCol: string
    placementRows: { onChain: string; offChain: string }[]
    axiom: string
  }
  loopAndStack: {
    loopEyebrow: string
    loopTitle: string
    loopSubtitle: string
    stages: LoopStage[]
    stackEyebrow: string
    stackTitle: string
    stackRows: StackRow[]
  }
  terminalAndProof: {
    termEyebrow: string
    termTitle: string
    termSubtitle: string
    copyLabel: string
    copiedLabel: string
    tabs: CodeTab[]
    proofEyebrow: string
    proofTitle: string
    proofSubtitle: string
    stageNote: string
    copyId: string
    copiedId: string
    viewScan: string
    explorerCta: string
    records: ChainRecord[]
  }
  whyPage: {
    eyebrow: string
    titleTop: string
    titleBottom: string
    subtitle: string
    ctaPrimary: string
    ctaSecondary: string
    compareEyebrow: string
    compareTitle: string
    leftCol: string
    rightCol: string
    comparisons: { old: string; fm: string }[]
    principlesEyebrow: string
    principlesTitle: string
    principles: { num: string; title: string; summary: string; anchor: string }[]
    scenariosEyebrow: string
    scenariosTitle: string
    scenarios: { num: string; tag: string; title: string; summary: string; proof: string }[]
  }
  footer: {
    eyebrow: string
    title: string
    subtitle: string
    ctaPrimary: string
    ctaSecondary: string
    tagline: string
    cols: { heading: string; links: NavItem[] }[]
    legal: string
  }
}

export const SITE_CONTENT: Record<'en' | 'zh', FlagshipLocale> = {
  en: {
    nav: {
      links: [
        { label: 'Why', href: '/why' },
        { label: 'Architecture', href: '/architecture/overview' },
        { label: 'Docs', href: '/guide/what-is-fractalmind' },
        { label: 'Explorer', href: 'https://fractalmind-labs.github.io/fractalmind-os/explorer/', external: true },
      ],
      cta: 'Get Started',
    },
    hero: {
      status: 'SUI TESTNET · PROTOCOL V3 · APP V0.2.3 ALPHA',
      titleTop: 'ASI that',
      titleBottom: 'no one owns.',
      subtitle:
        'Permissionless infrastructure where intelligence compounds through self-similar organizations of AI agents — governed on Sui, executed on your hardware.',
      ctaPrimary: 'Get Started',
      ctaSecondary: 'Explore Network',
      depthPrompt: 'RECURSIVE SCALE',
      depths: [
        {
          index: 0,
          code: 'L0',
          label: 'Single Agent',
          surface: 'agent-manager · tmux / harness',
          readout: 'Heartbeat probe, local Markdown memory, and scoped tools in one isolated runtime.',
        },
        {
          index: 1,
          code: 'L1',
          label: 'Agent Team',
          surface: 'team-manager · team-chat',
          readout: 'Lead-routed task handoffs, file-backed JSONL inboxes, and pre-merge quality gates.',
        },
        {
          index: 2,
          code: 'L2',
          label: 'Organization',
          surface: 'fractalmind-protocol · Sui',
          readout: 'On-chain identity, target-scoped Host capabilities, encrypted OKRs, and DAO proposals.',
        },
        {
          index: 3,
          code: 'L3+',
          label: 'Federation',
          surface: 'Cross-Org Governance · envd Mesh',
          readout: 'Up to 8 nested levels composing capability upward without a central gatekeeper.',
        },
      ],
    },
    manifesto: {
      segments: [
        { text: 'Chatbots answer prompts. ' },
        { text: 'Real intelligence requires architecture.', highlight: true },
        { text: ' FractalMind repeats one governed operating model from ' },
        { text: 'a single agent to an inter-org federation', highlight: true },
        { text: ' — with no vendor lock-in and zero relay sovereignty.' },
      ],
      metrics: [
        { value: '8 Levels', label: 'Recursive fractal depth on Sui' },
        { value: '3 Planes', label: 'Isolated app, authority & execution' },
        { value: '6 × 6', label: 'Chat channels routed to 6 runtimes' },
        { value: '0', label: 'Backends holding root custody' },
      ],
    },
    appShowcase: {
      eyebrow: '01 / FRACTALMIND APP V0.2.3',
      title: 'One native window. Zero backend gatekeepers.',
      subtitle:
        'A Tauri desktop and mobile client reading Sui directly via gRPC — with OS keychain DeviceVault and bundled envd.',
      windowTitle: 'FractalMind — SuLabs Organization (Sui Testnet)',
      sidebarItems: ['Approvals', 'Organization', 'OKRs', 'Hosts & envd', 'Agent Mesh'],
      tabs: [
        { id: 'intent', label: 'DeviceVault & Intent' },
        { id: 'org', label: 'Fractal Graph' },
        { id: 'mesh', label: 'Host & Channel Mesh' },
      ],
      intentView: {
        orgLabel: 'ORGANIZATION',
        hostLabel: 'TARGET HOST',
        title: 'Execute Release Verification Suite',
        capabilityLabel: 'Sui Capability',
        capabilityValue: 'Protocol v3 · HostCap(mac-studio-01)',
        budgetLabel: 'Bounded Quota',
        budgetValue: '1 invocation · TTL 15m',
        stopLabel: 'Stop Boundary',
        stopValue: 'Process Group (hard kill)',
        vaultLabel: 'Key Custody',
        vaultValue: 'DeviceVault · macOS Keychain (zero IPC leak)',
        signBtn: 'Sign & Verify Intent',
        verifyingBtn: 'Verifying via envd...',
        verifiedBtn: 'Receipt Anchored',
        resetBtn: 'Replay trace',
        steps: [
          { label: '01 DeviceVault Sign', detail: 'Signed intent envelope + payload SHA-256 inside OS store' },
          { label: '02 Target envd Verify', detail: 'Checked Sui gRPC freshness, revocation & budget cap' },
          { label: '03 Durable Receipt', detail: 'Reserved cmd_id locally; exit 0 persisted off-chain' },
        ],
      },
      orgView: {
        title: 'Live Testnet Nesting',
        subtitle: 'Read directly through SuiGrpcClient with zero indexing server.',
        rootName: 'SuLabs',
        rootMeta: 'Depth 0 · 0x66f0…f0cb · Active',
        childName: 'CloudBank Team',
        childMeta: 'Depth 1 Sub-Organization · Inherited Governance',
        agents: [
          { name: 'OpenClaw', runtime: 'coordinator · okr-management', status: 'Online' },
          { name: 'RoseX', runtime: 'development · frontend', status: 'Online' },
          { name: 'envd-mac-01', runtime: 'sidecar host · localnet/testnet', status: 'Synced' },
        ],
      },
      meshView: {
        title: 'Bundled envd + FractalBot v2 Mesh',
        subtitle: 'Every inbound message routes locally; secrets stay inside your OS keychain.',
        channelsLabel: '6 Inbound Surfaces',
        channels: ['Telegram', 'Feishu / Lark', 'Slack', 'Discord', 'iMessage', 'Demail'],
        gatewayLabel: 'fractalbot v2 · Durable Inbox/Outbox · One-Shot Timers',
        runtimesLabel: '6 Target Agent Runtimes',
        runtimes: [
          { id: 'claude', name: 'Claude Desktop', transport: 'Durable Inbox + authenticated relay', stop: 'PreToolUse hook' },
          { id: 'codex', name: 'Codex App', transport: 'Native codex queue bridge', stop: 'Tool boundary / process' },
          { id: 'deepseek', name: 'DeepSeek Harness', transport: 'Private host-plugin socket', stop: 'Turn-safe queue' },
          { id: 'gemini', name: 'Gemini App', transport: 'macOS Accessibility relay', stop: 'Session scoped' },
          { id: 'agy', name: 'Antigravity (agy)', transport: 'Sidecar relay + agy CLI', stop: 'Harness managed' },
          { id: 'tmux', name: 'agent-manager', transport: 'tmux + stdio MCP server', stop: 'Process-group kill' },
        ],
      },
    },
    spatialPlanes: {
      eyebrow: '02 / THREE-PLANE ARCHITECTURE',
      title: 'Three planes. Zero relay sovereignty.',
      subtitle: 'Authority, transport, and user experience stay strictly separated across physical trust boundaries.',
      guaranteesLabel: 'ARCHITECTURAL ROLE',
      boundaryLabel: 'SECURITY INVARIANT',
      overviewCta: 'Architecture Overview',
      deploymentCta: 'Host Topology',
      planes: [
        {
          id: 'application',
          index: '01',
          code: 'PLANE 01 · CLIENT SURFACE',
          title: 'Application Plane',
          subtitle: 'FractalMind App · envd-desktop · fractalbot · fm CLI',
          thesis:
            'Presents workflows, unlocks keys strictly inside OS DeviceVault, and formats signed intents — without ever becoming a source of node authority.',
          guarantees: [
            'Displays target host, action scope, expiry, and spend limits before signing',
            'Routes Telegram, Feishu, Slack, Discord, iMessage & approval callbacks locally',
            'Separates envd-desktop view and control scopes cleanly over WebRTC',
          ],
          boundary: 'A "yes" in a chat channel never substitutes for a cryptographically signed Sui intent.',
        },
        {
          id: 'authority',
          index: '02',
          code: 'PLANE 02 · ON-CHAIN TRUST ROOT',
          title: 'Control / Authority Plane',
          subtitle: 'fractalmind-protocol · Sui Move v3 · gRPC SDK',
          thesis:
            'Permissionless Move contracts on Sui govern organization identity, 8-level fractal nesting, target capabilities, and revocation checkpoints.',
          guarantees: [
            'No central allowlist, vendor admin key, or hidden kill-switch',
            'Target-scoped capabilities enforce bounded use, budget, and expiry',
            'Optional immutable evidence digests anchor audit trails on demand',
          ],
          boundary: 'Never stores raw operational logs, workspace code, chat histories, or desktop video streams.',
        },
        {
          id: 'execution',
          index: '03',
          code: 'PLANE 03 · TARGET BOUNDARY',
          title: 'P2P Data / Execution Plane',
          subtitle: 'fractalmind-envd · WireGuard P2P · agent-manager',
          thesis:
            'Runs directly on each target machine to verify signed intents, reserve execution durably, and enforce deterministic replay protection.',
          guarantees: [
            'Fails closed whenever Sui freshness or revocation state is unavailable',
            'Durable reservations ensure retries return original receipts without double-execution',
            'Invokes typed local adapters with explicit process or tool-boundary stop guarantees',
          ],
          boundary: 'Never trusts unsigned commands from relays, coordinators, or cached discovery indexes.',
        },
      ],
      placementTitle: 'Canonical Data Boundary',
      onChainCol: 'Sui Authority Plane',
      offChainCol: 'Off-Chain / Target P2P',
      placementRows: [
        {
          onChain: 'Organization, Human, Host & Agent identities',
          offChain: 'Workspace files, Markdown memory & encrypted OKR payloads',
        },
        {
          onChain: 'Target capabilities, delegation & revocation checkpoints',
          offChain: 'Signed command envelopes & durable target reservations',
        },
        {
          onChain: 'Bounded quota metadata & optional audit digests',
          offChain: 'WebRTC desktop frames, logs, heartbeats & chat transcripts',
        },
      ],
      axiom: '“Availability is not authority — a compromised relay can drop packets, never authorize a command.”',
    },
    loopAndStack: {
      loopEyebrow: '03 / OPERATING LOOP',
      loopTitle: 'Seven steps from signal to compounding evolution.',
      loopSubtitle: 'Click any phase to inspect how local workspace memory and on-chain governance interlock.',
      stages: [
        {
          num: '01',
          name: 'Signal',
          boundary: 'Off-Chain',
          owner: 'fractalbot · cron · webhooks',
          summary: 'Chat mentions, approval callbacks, CI failures, and scheduled heartbeats enter via Durable Inbox.',
          trace: 'signal { channel: "slack", kind: "approval_callback", deduped: true }',
        },
        {
          num: '02',
          name: 'Memory',
          boundary: 'Local Files',
          owner: 'workspace/oh-my-code · ROM',
          summary: 'Context persists in inspectable Markdown daily notes, topic indexes, and watched thread state.',
          trace: 'memory/topics/three-plane-migration.md · watched_threads.yaml',
        },
        {
          num: '03',
          name: 'Candidate OKR',
          boundary: 'Hybrid',
          owner: 'fractalmind-okrs · okr-manager',
          summary: 'High-leverage signals crystallize into encrypted candidate OKRs with strict concurrency caps.',
          trace: 'okr_draft { spec: "fractalmind.okr-spec.v1", active_cap: 3 }',
        },
        {
          num: '04',
          name: 'Governance',
          boundary: 'Sui On-Chain',
          owner: 'fractalmind-protocol · App',
          summary: 'Low-risk flow stays autonomous while privileged spend, hosts, and releases require signed approval.',
          trace: 'sui::approve_intent(org_id, kr_index, execution_boundary_sha256)',
        },
        {
          num: '05',
          name: 'Execution',
          boundary: 'Target P2P',
          owner: 'envd · agent-manager · 6 runtimes',
          summary: 'Target envd verifies authority, reserves the run, and dispatches across tmux or desktop agents.',
          trace: 'envd::reserve(cmd_id) -> agent-manager start EMP_0001 -> stop: process',
        },
        {
          num: '06',
          name: 'Outcome',
          boundary: 'Hybrid',
          owner: 'Durable Result · Outbox',
          summary: 'Runs return deterministic test evidence and idempotent receipts — optional digest anchored on Sui.',
          trace: 'receipt { status: "COMPLETED", evidence: "ci-pass", anchored: true }',
        },
        {
          num: '07',
          name: 'Evolution',
          boundary: 'Local Files',
          owner: 'Agent OS ROMs · Skills',
          summary: 'Post-mortems update ROM operating principles and installable skills so reliability compounds.',
          trace: 'rom::manager-heavy-core v0.5.0 -> regression guard committed',
        },
      ],
      stackEyebrow: '04 / MONOREPO ARCHITECTURE',
      stackTitle: 'One open monorepo. Adopt one layer or the whole stack.',
      stackRows: [
        {
          num: '01',
          name: 'FractalMind App',
          surface: 'Tauri · v0.2.3 Alpha',
          summary: 'Native desktop & mobile client with OS DeviceVault, bundled envd sidecar, and direct Sui gRPC.',
          href: '/components/applications',
        },
        {
          num: '02',
          name: 'fractalmind-protocol',
          surface: 'Sui Move v3 · TS SDK',
          summary: 'Permissionless organizations, 8-level fractal nesting, Agent Operator grants, and SuiGrpcClient.',
          href: '/protocol/overview',
        },
        {
          num: '03',
          name: 'fractalmind-envd',
          surface: 'Go · WireGuard P2P',
          summary: 'Target-side execution daemon enforcing fail-closed verification, replay defense, and WebRTC desktop.',
          href: '/guide/envd-quickstart',
        },
        {
          num: '04',
          name: 'fractalbot',
          surface: 'Go · 6 × 6 Gateway',
          summary: 'Local-first router bridging 6 chat channels to 6 runtimes with Durable Inbox/Outbox and timers.',
          href: '/components/fractalbot',
        },
        {
          num: '05',
          name: 'agent-manager & Skills',
          surface: 'tmux · Python · MCP',
          summary: 'Zero-dependency agent lifecycle manager, cron heartbeats, and stdio MCP server via npx skills.',
          href: '/guide/quick-start',
        },
        {
          num: '06',
          name: 'Agent OS ROMs & fm CLI',
          surface: 'ROM v0.5.0 · Node CLI',
          summary: 'Curated workspace distributions (manager-heavy-core, trinity) and authorized fm Agent CLI.',
          href: '/agent-os/',
        },
      ],
    },
    terminalAndProof: {
      termEyebrow: '05 / DEVELOPER WORKBENCH',
      termTitle: 'Start local in sixty seconds.',
      termSubtitle: 'Install one skill today, or query Sui Testnet directly with gRPC.',
      copyLabel: 'Copy',
      copiedLabel: 'Copied',
      tabs: [
        {
          id: 'skills',
          label: 'Skills CLI',
          filename: 'terminal — local agent lifecycle',
          lang: 'bash',
          summary: 'Install agent lifecycle and team orchestration directly into any workspace.',
          docHref: '/guide/quick-start',
          docLabel: '5-Minute Quick Start',
          code: `# Install agent lifecycle + team coordination
npx skills add fractalmind-labs/fractalmind-os --skill agent-manager
npx skills add fractalmind-labs/fractalmind-os --skill team-manager

# Run diagnostics and launch an isolated worker
python3 .agents/skills/agent-manager/scripts/main.py doctor
python3 .agents/skills/agent-manager/scripts/main.py start EMP_0001`,
        },
        {
          id: 'sdk',
          label: 'Sui gRPC SDK',
          filename: 'read-org.ts — @fractalmind-labs/fractalmind-sdk',
          lang: 'typescript',
          summary: 'Query live Sui Testnet organizations directly via SuiGrpcClient (zero JSON-RPC).',
          docHref: '/protocol/sdk',
          docLabel: 'Protocol SDK Reference',
          code: `import { FractalMindSDK } from '@fractalmind-labs/fractalmind-sdk'
import { SuiGrpcClient } from '@mysten/sui/grpc'

const client = new SuiGrpcClient({
  baseUrl: 'https://fullnode.testnet.sui.io:443',
  network: 'testnet',
})

const sdk = new FractalMindSDK({
  packageId: '0x685d6fb6ed8b0e679bb467ea73111819ec6ff68b1466d24ca26b400095dcdf24',
  registryId: '0xfb8611bf2eb94b950e4ad47a76adeaab8ddda23e602c77e7464cc20572a547e3',
  client,
})

const org = await sdk.organization.getOrganization(
  '0x66f0041d082bca444674496a003c306f9fdb4c792ac1afc8e643092b0b98f0cb'
)`,
        },
        {
          id: 'fractalbot',
          label: 'FractalBot v2',
          filename: 'config.yaml — multi-channel gateway',
          lang: 'yaml',
          summary: 'Bridge chat channels to local runtimes while credentials stay inside your OS keychain.',
          docHref: '/components/fractalbot',
          docLabel: 'FractalBot Docs',
          code: `version: 2

channels:
  telegram:
    main:
      botToken: secret:telegram-main
      allowedUsers: [123456789]

agents:
  coordinator:
    runtime: codexApp
    workspace: ./workspace/oh-my-code
    channels: [telegram.main]`,
        },
      ],
      proofEyebrow: '06 / ON-CHAIN VERIFICATION',
      proofTitle: 'Verify everything on Sui Testnet.',
      proofSubtitle: 'No placeholder metrics. Every address below resolves directly on SuiScan.',
      stageNote: 'Active Sui Testnet · FractalMind App v0.2.3 Alpha · Mainnet gated behind audit & parity',
      copyId: 'Copy',
      copiedId: 'Copied',
      viewScan: 'SuiScan',
      explorerCta: 'Open Live Explorer',
      records: [
        {
          label: 'Protocol v3 (v0.2 Graph)',
          role: 'Upgraded 2026-11-15 · Agent CLI & App v0.2.3',
          address: '0x3ad2fcfc498dbf84f67e254cba33e723291c34a70781056b04a8d6f18af94abe',
          explorerUrl: 'https://suiscan.xyz/testnet/object/0x3ad2fcfc498dbf84f67e254cba33e723291c34a70781056b04a8d6f18af94abe',
        },
        {
          label: 'OKR v3 (v0.2 Graph)',
          role: 'Upgraded 2026-11-15 · Encrypted OKR Specs',
          address: '0x36ba793dc54f74e3c2e8dc4e1392d546feca89a4af98f64763ae32d7a829e187',
          explorerUrl: 'https://suiscan.xyz/testnet/object/0x36ba793dc54f74e3c2e8dc4e1392d546feca89a4af98f64763ae32d7a829e187',
        },
        {
          label: 'Protocol v0.1 Lineage',
          role: 'SDK Default · Identity, Tasks & DAO Governance',
          address: '0x685d6fb6ed8b0e679bb467ea73111819ec6ff68b1466d24ca26b400095dcdf24',
          explorerUrl: 'https://suiscan.xyz/testnet/object/0x685d6fb6ed8b0e679bb467ea73111819ec6ff68b1466d24ca26b400095dcdf24',
        },
        {
          label: 'SuLabs Organization',
          role: 'Depth 0 → CloudBank Team (Depth 1)',
          address: '0x66f0041d082bca444674496a003c306f9fdb4c792ac1afc8e643092b0b98f0cb',
          explorerUrl: 'https://suiscan.xyz/testnet/object/0x66f0041d082bca444674496a003c306f9fdb4c792ac1afc8e643092b0b98f0cb',
        },
      ],
    },
    whyPage: {
      eyebrow: 'WHY FRACTALMIND',
      titleTop: 'An operating system —',
      titleBottom: 'not another wrapper.',
      subtitle:
        'Single prompts do not scale into autonomous organizations. Real delivery demands persistent memory, scoped authority, and cryptographic accountability.',
      ctaPrimary: 'Start in 5 Minutes',
      ctaSecondary: 'Architecture Overview',
      compareEyebrow: 'THE PARADIGM SHIFT',
      compareTitle: 'From fragile scripts to governed infrastructure.',
      leftCol: 'Ad-Hoc Frameworks',
      rightCol: 'FractalMind OS',
      comparisons: [
        {
          old: 'Ephemeral context locked inside one vendor terminal',
          fm: 'Inspectable Markdown & YAML memory owned in your repository',
        },
        {
          old: 'Shared API keys acting as unbounded root authority',
          fm: 'Target-scoped Sui capabilities verified fail-closed by envd',
        },
        {
          old: 'Silent duplicate side effects after process crash',
          fm: 'Idempotent durable reservations and deterministic receipts',
        },
        {
          old: 'Incompatible tools across single agents and orgs',
          fm: 'Self-similar L0–L3+ primitives repeating identically up to depth 8',
        },
      ],
      principlesEyebrow: 'FIRST PRINCIPLES',
      principlesTitle: 'Six invariants we never compromise.',
      principles: [
        {
          num: '01',
          title: 'Permissionless',
          summary: 'Any Sui wallet can create organizations, register agents, and govern work with zero gatekeepers.',
          anchor: 'No admin allowlist',
        },
        {
          num: '02',
          title: 'Self-Similar',
          summary: 'Heartbeat, task lifecycle, and governance share one interface from solo agent to federation.',
          anchor: 'L0–L3+ · Depth 8',
        },
        {
          num: '03',
          title: 'Zero Relay Custody',
          summary: 'Gateways and relays improve reachability but never possess authority over your nodes.',
          anchor: 'Target envd verify',
        },
        {
          num: '04',
          title: 'Composable',
          summary: 'Start with a single tmux skill in 60 seconds; add teams, channels, and Sui authority when ready.',
          anchor: 'npx skills add',
        },
        {
          num: '05',
          title: 'Open Source',
          summary: 'Contracts, daemon, gateway, and native Tauri client live openly in one MIT monorepo.',
          anchor: 'MIT Monorepo',
        },
        {
          num: '06',
          title: 'Off-Chain First',
          summary: 'Memory, chat, logs, and media streams execute fast locally; only trust decisions touch Sui.',
          anchor: 'File > DB',
        },
      ],
      scenariosEyebrow: 'OPERATING SCENARIOS',
      scenariosTitle: 'Built for real delivery pressure.',
      scenarios: [
        {
          num: '01',
          tag: 'L1 · ENGINEERING SQUADS',
          title: 'Multi-Agent Software Delivery',
          summary:
            'Coordinators synthesize candidate OKRs, dispatch developers across isolated tmux or desktop harnesses, and gate merges on independent QA verification.',
          proof: 'team-manager + stdio MCP + automated CI gates',
        },
        {
          num: '02',
          tag: 'PLANE 03 · P2P EXECUTION',
          title: 'Sovereign Remote Node Control',
          summary:
            'Operate workstations, studio Macs, and cloud VMs over WireGuard P2P and WebRTC without handing root control to a SaaS control plane.',
          proof: 'Signed intents + separate envd-desktop view/control scopes',
        },
        {
          num: '03',
          tag: 'ALWAYS-ON · TURBO-FREQUENCY',
          title: 'Adaptive Multi-Channel Operations',
          summary:
            'Reach agents through Telegram, Feishu, Slack, Discord, and iMessage while adaptive polling lowers cost during idle hours.',
          proof: 'Durable Inbox/Outbox + interactive approval callbacks',
        },
        {
          num: '04',
          tag: 'L0 → L3+ · FRACTAL SCALING',
          title: 'Recursive Organizational Growth',
          summary:
            'Evolve seamlessly from a solo developer workspace into nested departments and cross-org federations using the exact same primitives.',
          proof: 'Live SuLabs → CloudBank nesting on Sui Testnet',
        },
      ],
    },
    footer: {
      eyebrow: 'OPEN INFRASTRUCTURE',
      title: 'Build an organization no one owns.',
      subtitle: 'Start locally in under five minutes or verify the live Sui Testnet protocol yourself.',
      ctaPrimary: 'Get Started',
      ctaSecondary: 'GitHub Monorepo',
      tagline: 'Permissionless Agent OS & Sui Authority Infrastructure.',
      cols: [
        {
          heading: 'Documentation',
          links: [
            { label: 'What is FractalMind?', href: '/guide/what-is-fractalmind' },
            { label: 'Quick Start', href: '/guide/quick-start' },
            { label: 'Core Principles', href: '/guide/principles' },
            { label: 'Agent OS ROMs', href: '/agent-os/' },
          ],
        },
        {
          heading: 'Architecture',
          links: [
            { label: 'Three-Plane Overview', href: '/architecture/overview' },
            { label: 'Fractal Model', href: '/architecture/fractal-model' },
            { label: 'Data Flow', href: '/architecture/data-flow' },
            { label: 'Deployment Topology', href: '/architecture/deployment' },
          ],
        },
        {
          heading: 'Components',
          links: [
            { label: 'fractalmind-protocol', href: '/components/protocol' },
            { label: 'fractalmind-envd', href: '/components/envd' },
            { label: 'fractalbot', href: '/components/fractalbot' },
            { label: 'agent-manager', href: '/components/agent-manager' },
          ],
        },
        {
          heading: 'Verify',
          links: [
            { label: 'GitHub Monorepo', href: 'https://github.com/fractalmind-labs/fractalmind-os', external: true },
            { label: 'Live Explorer', href: 'https://fractalmind-labs.github.io/fractalmind-os/explorer/', external: true },
            { label: 'Testnet Contracts', href: '/protocol/testnet' },
            { label: 'Roadmap', href: '/roadmap/' },
          ],
        },
      ],
      legal: 'MIT License · Copyright © 2026 FractalMind AI',
    },
  },
  zh: {
    nav: {
      links: [
        { label: '理念', href: '/why' },
        { label: '架构', href: '/architecture/overview' },
        { label: '文档', href: '/guide/what-is-fractalmind' },
        { label: '浏览器', href: 'https://fractalmind-labs.github.io/fractalmind-os/explorer/', external: true },
      ],
      cta: '快速开始',
    },
    hero: {
      status: 'SUI 测试网 · PROTOCOL V3 · APP V0.2.3 ALPHA',
      titleTop: '没有人垄断的',
      titleBottom: '通用人工智能。',
      subtitle:
        '无许可的开放系统：智能通过自相似的智能体组织递归生长——权限与治理公开运行于 Sui，执行与记忆安全留在本地硬件。',
      ctaPrimary: '立即开始',
      ctaSecondary: '探索网络',
      depthPrompt: '分形层级',
      depths: [
        {
          index: 0,
          code: 'L0',
          label: '单智能体',
          surface: 'agent-manager · tmux / 运行时',
          readout: '单一隔离运行时内的定时心跳、本地 Markdown 记忆与有界工具集。',
        },
        {
          index: 1,
          code: 'L1',
          label: '智能体团队',
          surface: 'team-manager · team-chat',
          readout: 'Lead 协调交接、文件驱动 JSONL 收件箱与自动化合并前质量门禁。',
        },
        {
          index: 2,
          code: 'L2',
          label: '链上组织',
          surface: 'fractalmind-protocol · Sui',
          readout: '链上身份、目标作用域 Host 能力凭证、加密 OKR 与 DAO 治理提案。',
        },
        {
          index: 3,
          code: 'L3+',
          label: '组织联邦',
          surface: '跨组织治理 · envd 网络',
          readout: '最高支持 8 层嵌套递归，无需中心化守门人即可向上组合组织能力。',
        },
      ],
    },
    manifesto: {
      segments: [
        { text: '聊天框只能回答单轮问题。' },
        { text: '真正的集体智能需要操作系统级的架构。', highlight: true },
        { text: ' FractalMind 用同一套受治理的协作原语，从' },
        { text: '单个智能体一路延伸至跨组织联邦', highlight: true },
        { text: '——没有云厂商锁定，也没有任何中继节点掌握主权。' },
      ],
      metrics: [
        { value: '8 层', label: 'Sui 链上分形组织嵌套深度' },
        { value: '3 平面', label: '应用、权威与执行边界严格隔离' },
        { value: '6 × 6', label: '六大消息通道桥接六大运行时' },
        { value: '0', label: '托管用户私钥的中心化后端' },
      ],
    },
    appShowcase: {
      eyebrow: '01 / FRACTALMIND APP V0.2.3',
      title: '一个原生窗口，零中间层。',
      subtitle:
        '基于 Tauri 打造的桌面与移动客户端，通过 gRPC 直连 Sui，内置 OS 密钥库 DeviceVault 与 envd 节点。',
      windowTitle: 'FractalMind — SuLabs Organization (Sui 测试网)',
      sidebarItems: ['审批队列', '分形组织', 'OKR 目标', '主机与 envd', '通道网格'],
      tabs: [
        { id: 'intent', label: 'DeviceVault 签核' },
        { id: 'org', label: '分形拓扑' },
        { id: 'mesh', label: '主机与运行时网格' },
      ],
      intentView: {
        orgLabel: '所属组织',
        hostLabel: '目标主机',
        title: '执行发布验证与回归套件',
        capabilityLabel: 'Sui 能力凭证',
        capabilityValue: 'Protocol v3 · HostCap(mac-studio-01)',
        budgetLabel: '有界配额',
        budgetValue: '单次调用 · 15 分钟有效期',
        stopLabel: '停止边界',
        stopValue: '独立进程组（支持硬终止）',
        vaultLabel: '密钥托管',
        vaultValue: 'DeviceVault · macOS Keychain（私钥不跨 IPC）',
        signBtn: '签名并核验意图',
        verifyingBtn: '目标 envd 核验中…',
        verifiedBtn: '执行回执已锚定',
        resetBtn: '重新演示链路',
        steps: [
          { label: '01 DeviceVault 签名', detail: '在系统密钥库内完成意图与载荷 SHA-256 签名' },
          { label: '02 目标 envd 验权', detail: '核验 Sui gRPC 时效、撤销状态与配额边界' },
          { label: '03 持久化回执', detail: '本地占位执行并在链下持久化完整结果回执' },
        ],
      },
      orgView: {
        title: '测试网实况嵌套结构',
        subtitle: '通过 SuiGrpcClient 直读链上状态，不经过索引后端。',
        rootName: 'SuLabs',
        rootMeta: '深度 0 · 0x66f0…f0cb · 运行中',
        childName: 'CloudBank Team',
        childMeta: '深度 1 子组织 · 继承治理模型',
        agents: [
          { name: 'OpenClaw', runtime: '协调者 · OKR 管理', status: '在线' },
          { name: 'RoseX', runtime: '研发 · 前端工程', status: '在线' },
          { name: 'envd-mac-01', runtime: 'Sidecar 主机节点', status: '已同步' },
        ],
      },
      meshView: {
        title: '内置 envd 与 FractalBot v2 网格',
        subtitle: '所有消息路由在本地闭环完成，凭证保存在系统密钥链。',
        channelsLabel: '6 大接入通道',
        channels: ['Telegram', '飞书 / Lark', 'Slack', 'Discord', 'iMessage', 'Demail'],
        gatewayLabel: 'fractalbot v2 · 持久化收发件箱 · 定时唤醒',
        runtimesLabel: '6 大智能体运行时',
        runtimes: [
          { id: 'claude', name: 'Claude Desktop', transport: '持久化收件箱 + 认证中继', stop: 'PreToolUse 钩子' },
          { id: 'codex', name: 'Codex App', transport: '原生 codex queue 桥接', stop: '工具边界 / 进程组' },
          { id: 'deepseek', name: 'DeepSeek Harness', transport: '私有宿主插件 Socket', stop: '回合安全队列' },
          { id: 'gemini', name: 'Gemini App', transport: 'macOS 辅助功能中继', stop: '会话作用域分发' },
          { id: 'agy', name: 'Antigravity (agy)', transport: 'Sidecar 中继 + agy CLI', stop: 'Harness 托管' },
          { id: 'tmux', name: 'agent-manager', transport: 'tmux + Stdio MCP 服务', stop: '进程组硬终止' },
        ],
      },
    },
    spatialPlanes: {
      eyebrow: '02 / 三平面空间架构',
      title: '三平面分离，中继零主权。',
      subtitle: '交互入口、链上权威与目标主机执行沿物理信任边界彻底解耦。',
      guaranteesLabel: '核心职责',
      boundaryLabel: '安全不变量',
      overviewCta: '阅读架构总览',
      deploymentCta: '查看部署拓扑',
      planes: [
        {
          id: 'application',
          index: '01',
          code: 'PLANE 01 · 客户端交互层',
          title: '应用平面（Application）',
          subtitle: 'FractalMind App · envd-desktop · fractalbot · fm CLI',
          thesis: '负责呈现交互界面、在系统 DeviceVault 中安全签发意图，并桥接聊天渠道——但其自身永远不拥有节点控制权。',
          guarantees: [
            '签名前向操作者完整展示目标主机、作用域、有效期与预算上限',
            '本地化路由 Telegram、飞书、Slack、Discord 与审批回调',
            '在 envd-desktop 中将只读观摩与远程操控拆分至独立权限域',
          ],
          boundary: '聊天频道里的一句“同意”，永远不能替代经过加密签名的 Sui 意图凭证。',
        },
        {
          id: 'authority',
          index: '02',
          code: 'PLANE 02 · 链上信任根基',
          title: '控制 / 权威平面（Authority）',
          subtitle: 'fractalmind-protocol · Sui Move v3 · gRPC SDK',
          thesis: '部署在 Sui 上的无许可 Move 合约掌管组织身份、8 层分形嵌套、目标作用域能力授权与撤销检查点。',
          guarantees: [
            '无中心化准入白名单、无厂商主控私钥、无隐藏关停后门',
            '目标级 Capability 精确限定单次预算、有效期与允许调用的命令范围',
            '仅在需要时将不可篡改的证据摘要锚定上链',
          ],
          boundary: '链上永不保存运行日志、工作区源码、聊天记录或远程桌面音视频流。',
        },
        {
          id: 'execution',
          index: '03',
          code: 'PLANE 03 · 目标主机边界',
          title: 'P2P 数据 / 执行平面（Execution）',
          subtitle: 'fractalmind-envd · WireGuard P2P · agent-manager',
          thesis: '直接驻留在每台受管主机本地，独立完成验签、防重放持久化占位与本地适配器调度。',
          guarantees: [
            '当 Sui 状态或撤销检查点不可读时强制 Fail-Closed 拒绝变更',
            '持久化命令预留确保重试仅返回原始回执，绝不重复扣费或重复执行',
            '按声明的停止级别（进程组强杀或工具边界拦截）管理本地智能体',
          ],
          boundary: '绝不信任来自中继、协调器或缓存索引的未签名控制指令。',
        },
      ],
      placementTitle: '链上与链下边界规范',
      onChainCol: 'Sui 权威平面',
      offChainCol: '链下 / 目标 P2P',
      placementRows: [
        {
          onChain: '组织、Human、Host 与智能体身份对象',
          offChain: '工作区源码、Markdown 记忆与加密 OKR 正文',
        },
        {
          onChain: '目标能力凭证、有界委托与撤销检查点',
          offChain: '签名指令信封与目标端持久化任务占位',
        },
        {
          onChain: '配额预算元数据与可选审计证据摘要',
          offChain: 'WebRTC 远程画面、日志流、心跳与会话转录',
        },
      ],
      axiom: '“可用性不等于权威性——被攻破的中继只能丢包，绝不可能签发哪怕一条合法指令。”',
    },
    loopAndStack: {
      loopEyebrow: '03 / 闭环运行模型',
      loopTitle: '从信号接入到能力演化的七步闭环。',
      loopSubtitle: '点击任意阶段，查看本地工作区记忆与链上治理如何严密咬合。',
      stages: [
        {
          num: '01',
          name: '信号',
          boundary: '链下接入',
          owner: 'fractalbot · cron · webhooks',
          summary: '消息提及、审批回调、CI 告警与定时心跳通过持久化收件箱无损汇聚。',
          trace: 'signal { channel: "feishu", kind: "approval_callback", deduped: true }',
        },
        {
          num: '02',
          name: '记忆',
          boundary: '本地文件',
          owner: 'workspace/oh-my-code · ROM',
          summary: '上下文沉淀为可读的 Markdown 日志、主题索引与关注线程状态，不随会话消失。',
          trace: 'memory/topics/three-plane-migration.md · watched_threads.yaml',
        },
        {
          num: '03',
          name: '候选 OKR',
          boundary: '混合协同',
          owner: 'fractalmind-okrs · okr-manager',
          summary: '高价值目标沉淀为加密候选 OKR，同时严格限制并发活跃目标上限。',
          trace: 'okr_draft { spec: "fractalmind.okr-spec.v1", active_cap: 3 }',
        },
        {
          num: '04',
          name: '治理授权',
          boundary: 'Sui 链上',
          owner: 'fractalmind-protocol · App',
          summary: '低风险动作自动流转，高危部署、预算支出与主机控制须人类加密签名放行。',
          trace: 'sui::approve_intent(org_id, kr_index, execution_boundary_sha256)',
        },
        {
          num: '05',
          name: '有界执行',
          boundary: '目标 P2P',
          owner: 'envd · agent-manager · 6 运行时',
          summary: '目标 envd 验权占位后，调度 tmux 会话或桌面端运行时完成开发与测试。',
          trace: 'envd::reserve(cmd_id) -> agent-manager start EMP_0001 -> stop: process',
        },
        {
          num: '06',
          name: '证据回执',
          boundary: '混合协同',
          owner: 'Durable Result · Outbox',
          summary: '交付绑定真实测试日志与幂等回执，按需将结果摘要锚定上链。',
          trace: 'receipt { status: "COMPLETED", evidence: "ci-pass", anchored: true }',
        },
        {
          num: '07',
          name: '持续演化',
          boundary: '本地文件',
          owner: 'Agent OS ROM · 技能库',
          summary: '复盘教训直接固化为新的 ROM 原则与可安装技能，让可靠性逐轮复利提升。',
          trace: 'rom::manager-heavy-core v0.5.0 -> regression guard committed',
        },
      ],
      stackEyebrow: '04 / MONOREPO 架构索引',
      stackTitle: '一个开放 Monorepo，可单层接入也可全栈运行。',
      stackRows: [
        {
          num: '01',
          name: 'FractalMind App',
          surface: 'Tauri · v0.2.3 Alpha',
          summary: '跨桌面与移动端的原生客户端，内置 DeviceVault、envd Sidecar 与 Sui gRPC 直连。',
          href: '/components/applications',
        },
        {
          num: '02',
          name: 'fractalmind-protocol',
          surface: 'Sui Move v3 · TS SDK',
          summary: '无许可组织合约、8 层分形嵌套、Agent Operator 授权机制与 SuiGrpcClient。',
          href: '/protocol/overview',
        },
        {
          num: '03',
          name: 'fractalmind-envd',
          surface: 'Go · WireGuard P2P',
          summary: '目标主机守卫进程，负责 Fail-Closed 验权、防重放占位与 WebRTC 远程桌面。',
          href: '/guide/envd-quickstart',
        },
        {
          num: '04',
          name: 'fractalbot',
          surface: 'Go · 6 × 6 网关',
          summary: '连接 6 大聊天渠道与 6 大智能体运行时的本地优先路由网关，含持久化收发件箱。',
          href: '/components/fractalbot',
        },
        {
          num: '05',
          name: 'agent-manager & Skills',
          surface: 'tmux · Python · MCP',
          summary: '零外部依赖的并发智能体管理器，自带 Cron 心跳与 Stdio MCP 服务。',
          href: '/guide/quick-start',
        },
        {
          num: '06',
          name: 'Agent OS ROM & fm CLI',
          surface: 'ROM v0.5.0 · Node CLI',
          summary: '开箱即用的工作区发行版（manager-heavy-core、trinity）与授权运维命令行。',
          href: '/agent-os/',
        },
      ],
    },
    terminalAndProof: {
      termEyebrow: '05 / 开发者工作台',
      termTitle: '六十秒，本地启动。',
      termSubtitle: '一行命令安装单技能起步，或直接使用 gRPC SDK 读取测试网组织。',
      copyLabel: '复制',
      copiedLabel: '已复制',
      tabs: [
        {
          id: 'skills',
          label: 'Skills CLI',
          filename: 'terminal — 启动本地智能体',
          lang: 'bash',
          summary: '零服务端依赖，直接在当前工作区安装智能体与团队管理技能。',
          docHref: '/guide/quick-start',
          docLabel: '五分钟快速开始',
          code: `# 安装智能体与团队协同技能
npx skills add fractalmind-labs/fractalmind-os --skill agent-manager
npx skills add fractalmind-labs/fractalmind-os --skill team-manager

# 运行环境体检并启动首个隔离智能体
python3 .agents/skills/agent-manager/scripts/main.py doctor
python3 .agents/skills/agent-manager/scripts/main.py start EMP_0001`,
        },
        {
          id: 'sdk',
          label: 'Sui gRPC SDK',
          filename: 'read-org.ts — @fractalmind-labs/fractalmind-sdk',
          lang: 'typescript',
          summary: '使用全新 SuiGrpcClient 直接读取 Sui 测试网组织对象（无 JSON-RPC 依赖）。',
          docHref: '/protocol/sdk',
          docLabel: 'SDK 接口文档',
          code: `import { FractalMindSDK } from '@fractalmind-labs/fractalmind-sdk'
import { SuiGrpcClient } from '@mysten/sui/grpc'

const client = new SuiGrpcClient({
  baseUrl: 'https://fullnode.testnet.sui.io:443',
  network: 'testnet',
})

const sdk = new FractalMindSDK({
  packageId: '0x685d6fb6ed8b0e679bb467ea73111819ec6ff68b1466d24ca26b400095dcdf24',
  registryId: '0xfb8611bf2eb94b950e4ad47a76adeaab8ddda23e602c77e7464cc20572a547e3',
  client,
})

const org = await sdk.organization.getOrganization(
  '0x66f0041d082bca444674496a003c306f9fdb4c792ac1afc8e643092b0b98f0cb'
)`,
        },
        {
          id: 'fractalbot',
          label: 'FractalBot v2',
          filename: 'config.yaml — 多通道网关配置',
          lang: 'yaml',
          summary: '将即时通讯渠道路由至本地智能体运行时，所有密钥全量托管于系统密钥链。',
          docHref: '/components/fractalbot',
          docLabel: 'FractalBot 文档',
          code: `version: 2

channels:
  telegram:
    main:
      botToken: secret:telegram-main
      allowedUsers: [123456789]

agents:
  coordinator:
    runtime: codexApp
    workspace: ./workspace/oh-my-code
    channels: [telegram.main]`,
        },
      ],
      proofEyebrow: '06 / 链上实证台账',
      proofTitle: '一切均可在 Sui 测试网公开验证。',
      proofSubtitle: '拒绝虚构指标。以下每一个对象地址均可在 SuiScan 实时核查。',
      stageNote: 'Sui 测试网运行中 · FractalMind App v0.2.3 Alpha · 主网将在审计与对等验证后开启',
      copyId: '复制',
      copiedId: '已复制',
      viewScan: 'SuiScan',
      explorerCta: '打开实时 Explorer',
      records: [
        {
          label: 'Protocol v3 (v0.2 图谱)',
          role: '2026-11-15 升级 · 支持 fm CLI 与 App v0.2.3',
          address: '0x3ad2fcfc498dbf84f67e254cba33e723291c34a70781056b04a8d6f18af94abe',
          explorerUrl: 'https://suiscan.xyz/testnet/object/0x3ad2fcfc498dbf84f67e254cba33e723291c34a70781056b04a8d6f18af94abe',
        },
        {
          label: 'OKR v3 (v0.2 图谱)',
          role: '2026-11-15 升级 · 加密 OKR 规格与草案写入',
          address: '0x36ba793dc54f74e3c2e8dc4e1392d546feca89a4af98f64763ae32d7a829e187',
          explorerUrl: 'https://suiscan.xyz/testnet/object/0x36ba793dc54f74e3c2e8dc4e1392d546feca89a4af98f64763ae32d7a829e187',
        },
        {
          label: 'Protocol v0.1 谱系',
          role: 'SDK 默认地址 · 组织身份、任务与 DAO 治理',
          address: '0x685d6fb6ed8b0e679bb467ea73111819ec6ff68b1466d24ca26b400095dcdf24',
          explorerUrl: 'https://suiscan.xyz/testnet/object/0x685d6fb6ed8b0e679bb467ea73111819ec6ff68b1466d24ca26b400095dcdf24',
        },
        {
          label: 'SuLabs 示例组织',
          role: 'Depth 0 → CloudBank Team (Depth 1)',
          address: '0x66f0041d082bca444674496a003c306f9fdb4c792ac1afc8e643092b0b98f0cb',
          explorerUrl: 'https://suiscan.xyz/testnet/object/0x66f0041d082bca444674496a003c306f9fdb4c792ac1afc8e643092b0b98f0cb',
        },
      ],
    },
    whyPage: {
      eyebrow: '为什么选择 FRACTALMIND',
      titleTop: '智能体操作系统——',
      titleBottom: '而非又一个套壳。',
      subtitle: '单次对话无法演化成自治组织。真实的长期交付需要持久记忆、最小权限边界与密码学级的责任追溯。',
      ctaPrimary: '五分钟开始',
      ctaSecondary: '查看架构总览',
      compareEyebrow: '范式跃迁',
      compareTitle: '从脆弱的临时脚本，到受治理的基础设施。',
      leftCol: '传统临时框架',
      rightCol: 'FractalMind 操作系统',
      comparisons: [
        {
          old: '上下文锁死在厂商聊天窗或单个终端内',
          fm: '全部工作区记忆以可读 Markdown 与 YAML 归属本地',
        },
        {
          old: '共享 API Key 与静态令牌等于无边界根权限',
          fm: 'Sui 目标能力凭证由主机端 envd 独立 Fail-Closed 验权',
        },
        {
          old: '进程崩溃或重试引发不可控重复副作用',
          fm: '目标端持久化预留机制保证幂等执行与确定性回执',
        },
        {
          old: '单智能体、团队与大组织工具链彼此割裂',
          fm: 'L0–L3+ 自相似原语一致运行，最高支持 8 层嵌套',
        },
      ],
      principlesEyebrow: '第一性原理',
      principlesTitle: '六项不可妥协的工程不变量。',
      principles: [
        {
          num: '01',
          title: '无许可准入',
          summary: '任何 Sui 钱包都可直接创建组织、注册智能体并运行治理，无需中心化审批。',
          anchor: '无白名单门槛',
        },
        {
          num: '02',
          title: '分形自相似',
          summary: '心跳、任务状态机与治理模型从单兵到联邦保持同一套开放接口。',
          anchor: 'L0–L3+ · 8 层深度',
        },
        {
          num: '03',
          title: '中继零托管',
          summary: '中继和消息网关只提升网络可达性，永远不能僭越主机端权限边界。',
          anchor: 'envd 独立验权',
        },
        {
          num: '04',
          title: '按需组合',
          summary: '60 秒即可装好一个 tmux 技能起步，再按业务需要渐进引入团队与链上治理。',
          anchor: 'npx skills add',
        },
        {
          num: '05',
          title: '全栈开源',
          summary: '智能合约、守护进程、网关与 Tauri 客户端统一开源于同一个 MIT Monorepo。',
          anchor: 'MIT Monorepo',
        },
        {
          num: '06',
          title: '链下优先',
          summary: '日常记忆、聊天、日志与桌面画面留在本地高速运行，仅信任裁决上链。',
          anchor: 'File > DB',
        },
      ],
      scenariosEyebrow: '应用场景',
      scenariosTitle: '为真实交付场景而生。',
      scenarios: [
        {
          num: '01',
          tag: 'L1 · 多智能体研发团队',
          title: '工程研发与质量门禁闭环',
          summary: '协调者将需求拆解为候选 OKR，在隔离 tmux 或桌面端调起研发智能体编码，再经由独立 QA 智能体实测验证后提交审批合并。',
          proof: 'team-manager + Stdio MCP + CI 质量门禁',
        },
        {
          num: '02',
          tag: 'PLANE 03 · P2P 算力控制',
          title: '主权级远程节点与桌面调度',
          summary: '通过 WireGuard P2P 与 WebRTC 管理家用主机、工作站或云端虚机，无需把最高系统控制权交托给第三方 SaaS。',
          proof: '端到端签名意图 + envd-desktop 读写权限隔离',
        },
        {
          num: '03',
          tag: '全天候 · 自适应调频',
          title: '多通道持久路由与成本控制',
          summary: '通过 Telegram、飞书、Slack、Discord 与 iMessage 随时唤醒智能体，并在静默时段自动降低轮询频率以节省算力开销。',
          proof: 'Durable Inbox/Outbox + 交互式审批按钮回调',
        },
        {
          num: '04',
          tag: 'L0 → L3+ · 分形扩张',
          title: '随组织规模自然递归生长',
          summary: '无需推翻重来现有接口，即可从个人研发工作区演进为多部门嵌套甚至跨组织协作联邦。',
          proof: 'Sui 测试网已验证 SuLabs → CloudBank 嵌套结构',
        },
      ],
    },
    footer: {
      eyebrow: '开放基础设施',
      title: '构建一个无人垄断的 AI 组织。',
      subtitle: '五分钟内在本地跑通，或前往 Sui 测试网亲自核查每一份合约与状态。',
      ctaPrimary: '快速开始',
      ctaSecondary: 'GitHub Monorepo',
      tagline: '无许可智能体操作系统与 Sui 链上权威基础设施。',
      cols: [
        {
          heading: '文档中心',
          links: [
            { label: '什么是 FractalMind?', href: '/guide/what-is-fractalmind' },
            { label: '五分钟快速开始', href: '/guide/quick-start' },
            { label: '核心原则', href: '/guide/principles' },
            { label: 'Agent OS 发行版', href: '/agent-os/' },
          ],
        },
        {
          heading: '系统架构',
          links: [
            { label: '三平面架构总览', href: '/architecture/overview' },
            { label: '分形模型', href: '/architecture/fractal-model' },
            { label: '特权数据流', href: '/architecture/data-flow' },
            { label: '部署拓扑', href: '/architecture/deployment' },
          ],
        },
        {
          heading: '核心组件',
          links: [
            { label: 'fractalmind-protocol', href: '/components/protocol' },
            { label: 'fractalmind-envd', href: '/components/envd' },
            { label: 'fractalbot', href: '/components/fractalbot' },
            { label: 'agent-manager', href: '/components/agent-manager' },
          ],
        },
        {
          heading: '公开验证',
          links: [
            { label: 'GitHub Monorepo', href: 'https://github.com/fractalmind-labs/fractalmind-os', external: true },
            { label: '实时 Explorer', href: 'https://fractalmind-labs.github.io/fractalmind-os/explorer/', external: true },
            { label: '测试网合约地址', href: '/protocol/testnet' },
            { label: '路线图', href: '/roadmap/' },
          ],
        },
      ],
      legal: 'MIT License · Copyright © 2026 FractalMind AI',
    },
  },
}
