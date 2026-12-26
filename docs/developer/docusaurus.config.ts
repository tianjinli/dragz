import type {Config} from '@docusaurus/types';
import type * as Preset from '@docusaurus/preset-classic';
import {themes as prismThemes} from 'prism-react-renderer';

const config: Config = {
  title: 'dragz 文档',
  tagline: '插件式多租户后台底座使用手册与开发指南：Go · go-zero · PostgreSQL · React',
  favicon: 'favicon.svg',
  url: 'https://docs.dragz.local',
  baseUrl: '/',
  trailingSlash: false,
  onBrokenLinks: 'throw',
  onBrokenAnchors: 'warn',
  markdown: {
    format: 'detect',
  },

  i18n: {
    defaultLocale: 'zh-Hans',
    locales: ['zh-Hans'],
    localeConfigs: {
      'zh-Hans': {
        label: '简体中文',
        htmlLang: 'zh-CN',
      },
    },
  },

  presets: [
    [
      'classic',
      {
        docs: {
          routeBasePath: '/',
          sidebarPath: './sidebars.ts',
          showLastUpdateTime: true,
          sidebarCollapsible: true,
          sidebarCollapsed: false,
        },
        blog: false,
        theme: {
          customCss: './src/css/custom.css',
        },
        sitemap: {
          changefreq: 'weekly',
          priority: 0.5,
          lastmod: 'date',
        },
      } satisfies Preset.Options,
    ],
  ],

  themes: [
    [
      '@easyops-cn/docusaurus-search-local',
      {
        language: ['zh', 'en'],
        hashed: true,
        indexPages: true,
        indexBlog: false,
        docsRouteBasePath: '/',
        docsDir: 'docs',
        searchBarShortcut: true,
        searchBarShortcutHint: true,
        highlightSearchTermsOnTargetPage: true,
      },
    ],
  ],

  themeConfig: {
    image: 'logo.svg',
    metadata: [
      {name: 'keywords', content: 'dragz,多租户,插件化后台,go-zero,PostgreSQL RLS,React,权限系统,开发文档'},
      {name: 'theme-color', content: '#2563eb'},
    ],
    colorMode: {
      defaultMode: 'light',
      disableSwitch: false,
      respectPrefersColorScheme: true,
    },
    navbar: {
      title: 'dragz',
      logo: {
        alt: 'dragz logo',
        src: 'logo.svg',
        srcDark: 'logo-dark.svg',
      },
      items: [
        {to: '/guide/introduction', label: '新手入门', position: 'left', activeBasePath: 'guide'},
        {to: '/features/overview', label: '功能手册', position: 'left', activeBasePath: 'features'},
        {to: '/architecture/overview', label: '架构设计', position: 'left', activeBasePath: 'architecture'},
        {to: '/backend/conventions', label: '后端手册', position: 'left', activeBasePath: 'backend'},
        {to: '/frontend/overview', label: '前端手册', position: 'left', activeBasePath: 'frontend'},
        {to: '/plugin/overview', label: '插件开发', position: 'left', activeBasePath: 'plugin'},
        {to: '/database/overview', label: '数据库', position: 'left', activeBasePath: 'database'},
        {to: '/api/convention', label: '接口文档', position: 'left', activeBasePath: 'api'},
        {to: '/deploy/docker', label: '部署运维', position: 'left', activeBasePath: 'deploy'},
        {to: '/faq/startup', label: '常见问题', position: 'left', activeBasePath: 'faq'},
        {
          href: 'https://github.com/tianjinli/dragz',
          label: 'GitHub',
          position: 'right',
        },
      ],
    },
    footer: {
      style: 'dark',
      links: [
        {
          title: '入门与功能',
          items: [
            {label: '项目介绍', to: '/guide/introduction'},
            {label: '快速开始', to: '/guide/quick-start'},
            {label: '功能清单与菜单地图', to: '/guide/feature-list'},
            {label: '功能模块总览', to: '/features/overview'},
          ],
        },
        {
          title: '架构与后端',
          items: [
            {label: '总体架构', to: '/architecture/overview'},
            {label: '多租户与 SaaS 架构', to: '/architecture/multi-tenant'},
            {label: '后端开发规范', to: '/backend/conventions'},
            {label: '手写 CRUD 实战', to: '/backend/crud-tutorial'},
          ],
        },
        {
          title: '前端与插件',
          items: [
            {label: '前端工程概览', to: '/frontend/overview'},
            {label: '路由与菜单驱动', to: '/frontend/routing-menu'},
            {label: '插件体系总览', to: '/plugin/overview'},
            {label: '独立打包与交付', to: '/plugin/package'},
          ],
        },
        {
          title: '数据库与运维',
          items: [
            {label: '数据库设计规范', to: '/database/overview'},
            {label: '接口通用规范', to: '/api/convention'},
            {label: 'Docker Compose 部署', to: '/deploy/docker'},
            {label: '常见问题', to: '/faq/startup'},
          ],
        },
      ],
      copyright: `Copyright © ${new Date().getFullYear()} dragz. 本手册基于仓库源码编写 · MIT License`,
    },
    prism: {
      theme: prismThemes.github,
      darkTheme: prismThemes.dracula,
      additionalLanguages: ['go', 'sql', 'bash', 'yaml', 'json', 'docker'],
    },
    tableOfContents: {
      minHeadingLevel: 2,
      maxHeadingLevel: 3,
    },
    docs: {
      sidebar: {
        hideable: true,
        autoCollapseCategories: false,
      },
    },
  } satisfies Preset.ThemeConfig,
};

export default config;
