import { defineConfig } from 'vitepress'

export default defineConfig({
  base: '/fractalmind-os/',
  appearance: 'dark',
  title: 'FractalMind AI',
  description:
    'ASI that no one owns — permissionless, decentralized infrastructure where intelligence grows through self-similar organizations of AI agents, governed on Sui and executed locally.',
  head: [
    ['link', { rel: 'icon', type: 'image/svg+xml', href: '/fractalmind-os/logo.svg' }],
    ['meta', { name: 'theme-color', content: '#000000' }],
    ['meta', { property: 'og:type', content: 'website' }],
    ['meta', { property: 'og:title', content: 'FractalMind AI — ASI that no one owns' }],
    [
      'meta',
      {
        property: 'og:description',
        content:
          'Permissionless, decentralized infrastructure where intelligence grows through self-similar organizations of AI agents — governed on Sui, executed locally.',
      },
    ],
    ['meta', { name: 'twitter:card', content: 'summary_large_image' }],
    ['meta', { name: 'twitter:title', content: 'FractalMind AI — ASI that no one owns' }],
    [
      'meta',
      {
        name: 'twitter:description',
        content:
          'Open-source Agent OS, Sui Authority Plane, Target-Side envd Execution, and Multi-Channel Gateway in one monorepo.',
      },
    ],
    ['link', { rel: 'preconnect', href: 'https://fonts.googleapis.com' }],
    ['link', { rel: 'preconnect', href: 'https://fonts.gstatic.com', crossorigin: '' }],
    [
      'link',
      {
        rel: 'stylesheet',
        href: 'https://fonts.googleapis.com/css2?family=Inter:wght@300;400;500;600;700&family=JetBrains+Mono:wght@400;500&display=swap',
      },
    ],
  ],

  themeConfig: {
    logo: '/logo.svg',
    siteTitle: 'FractalMind AI',

    nav: [
      { text: 'Why FractalMind', link: '/why' },
      {
        text: 'Docs',
        items: [
          { text: 'What is FractalMind?', link: '/guide/what-is-fractalmind' },
          { text: 'Quick Start', link: '/guide/quick-start' },
          { text: 'Core Principles', link: '/guide/principles' },
        ],
      },
      { text: 'Architecture', link: '/architecture/overview' },
      { text: 'Components', link: '/components/overview' },
      { text: 'Protocol', link: '/protocol/overview' },
      { text: 'Agent OS', link: '/agent-os/' },
      { text: 'Roadmap', link: '/roadmap/' },
      {
        text: 'Explorer',
        link: 'https://fractalmind-labs.github.io/fractalmind-os/explorer/',
        target: '_blank',
      },
    ],

    sidebar: {
      '/guide/': [
        {
          text: 'Introduction',
          items: [
            { text: 'What is FractalMind?', link: '/guide/what-is-fractalmind' },
            { text: 'Core Principles', link: '/guide/principles' },
            { text: 'Quick Start', link: '/guide/quick-start' },
          ],
        },
        {
          text: 'Setup Guides',
          items: [
            { text: 'envd Quick Start', link: '/guide/envd-quickstart' },
          ],
        },
      ],
      '/architecture/': [
        {
          text: 'Architecture',
          items: [
            { text: 'Three-Plane Overview', link: '/architecture/overview' },
            { text: 'Fractal Model', link: '/architecture/fractal-model' },
            { text: 'Data Flow', link: '/architecture/data-flow' },
            { text: 'Deployment', link: '/architecture/deployment' },
            { text: 'Design Decisions', link: '/architecture/design-decisions' },
          ],
        },
      ],
      '/components/': [
        {
          text: 'Components',
          items: [
            { text: 'Plane Classification', link: '/components/overview' },
            { text: 'fractalmind-protocol', link: '/components/protocol' },
            { text: 'fractalmind-envd', link: '/components/envd' },
            { text: 'fractalbot', link: '/components/fractalbot' },
            { text: 'agent-manager', link: '/components/agent-manager' },
            { text: 'team-manager', link: '/components/team-manager' },
            { text: 'okr-manager', link: '/components/okr-manager' },
            { text: 'team-chat', link: '/components/team-chat' },
            { text: 'Tool Skills', link: '/components/tool-skills' },
            { text: 'Applications', link: '/components/applications' },
          ],
        },
      ],
      '/protocol/': [
        {
          text: 'Protocol',
          items: [
            { text: 'Overview', link: '/protocol/overview' },
            { text: 'TypeScript SDK', link: '/protocol/sdk' },
            { text: 'Testnet Deployment', link: '/protocol/testnet' },
          ],
        },
      ],
      '/agent-os/': [
        {
          text: 'Agent OS',
          items: [
            { text: 'ROM Catalog', link: '/agent-os/' },
            { text: 'Installation Guide', link: '/agent-os/install' },
          ],
        },
        {
          text: 'Available ROMs',
          items: [
            { text: 'manager-heavy-core', link: '/agent-os/roms/manager-heavy-core' },
            { text: 'trinity', link: '/agent-os/roms/trinity' },
            { text: 'mentor-coordinator-core', link: '/agent-os/roms/mentor-coordinator-core' },
          ],
        },
      ],
      '/roadmap/': [
        {
          text: 'Roadmap',
          items: [
            { text: 'Overview', link: '/roadmap/' },
          ],
        },
      ],
    },

    socialLinks: [
      { icon: 'github', link: 'https://github.com/fractalmind-labs/fractalmind-os' },
    ],

    footer: {
      message: 'Released under the MIT License.',
      copyright: 'Copyright 2026 FractalMind AI',
    },

    search: {
      provider: 'local',
    },

    editLink: {
      pattern: 'https://github.com/fractalmind-labs/fractalmind-os/edit/main/docs/site/docs/:path',
      text: 'Edit this page on GitHub',
    },
  },
})
