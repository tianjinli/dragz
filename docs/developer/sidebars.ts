import type {SidebarsConfig} from '@docusaurus/plugin-content-docs';

const doc = (id: string, label: string) => ({type: 'doc' as const, id, label});

const sidebars: SidebarsConfig = {
  guide: [
    {
      type: 'category',
      label: '新手入门',
      collapsible: false,
      items: [
        doc('guide/introduction', '项目介绍'),
        doc('guide/quick-start', '快速开始'),
        doc('guide/feature-list', '功能清单与菜单地图'),
        doc('guide/directory', '目录结构'),
        doc('guide/env-config', '配置文件全解'),
      ],
    },
  ],
  features: [
    {
      type: 'category',
      label: '功能总览',
      collapsible: false,
      items: [doc('features/overview', '功能模块总览')],
    },
    {
      type: 'category',
      label: '组织与权限',
      collapsed: false,
      items: [
        doc('features/user', '用户管理'),
        doc('features/role', '角色管理'),
        doc('features/menu', '菜单管理'),
        doc('features/org', '部门与岗位'),
        doc('features/member-invite', '成员与邀请'),
      ],
    },
    {
      type: 'category',
      label: '多租户运营',
      collapsed: false,
      items: [doc('features/tenant-plan', '租户与套餐运营')],
    },
    {
      type: 'category',
      label: '系统与基础能力',
      collapsed: false,
      items: [
        doc('features/dictionary', '字典管理'),
        doc('features/config', '配置中心'),
        doc('features/notice', '通知公告与消息'),
        doc('features/file-storage', '文件与存储'),
        doc('features/mail', '邮件管理'),
        doc('features/sms', '短信管理'),
        doc('features/social-login', '社交登录与绑定'),
        doc('features/member', '会员中心'),
        doc('features/audit', '运维审计与会话'),
      ],
    },
  ],
  architecture: [
    {
      type: 'category',
      label: '架构设计',
      collapsible: false,
      items: [
        doc('architecture/overview', '总体架构'),
        doc('architecture/kernel-plugin', '内核与插件运行时'),
        doc('architecture/request-pipeline', '请求处理链与事务'),
        doc('architecture/auth-session', '认证与会话安全'),
        doc('architecture/rbac-datascope', 'RBAC 与数据权限'),
        doc('architecture/multi-tenant', '多租户与 SaaS 架构'),
      ],
    },
  ],
  backend: [
    {
      type: 'category',
      label: '开发规范与实战',
      collapsible: false,
      items: [
        doc('backend/conventions', '后端开发规范'),
        doc('backend/crud-tutorial', '手写 CRUD 实战'),
        doc('backend/codegen', '代码生成器 gen-module'),
        doc('backend/store-sqlc', '数据访问层与 sqlc'),
        doc('backend/error-i18n', '错误码与国际化'),
      ],
    },
    {
      type: 'category',
      label: '运行机制',
      collapsed: false,
      items: [
        doc('backend/jobs', '定时任务全解'),
        doc('backend/security', '安全、加密与限流'),
        doc('backend/quality', '测试与质量门禁'),
      ],
    },
  ],
  frontend: [
    {
      type: 'category',
      label: '前端手册',
      collapsible: false,
      items: [
        doc('frontend/overview', '前端工程概览'),
        doc('frontend/routing-menu', '路由与菜单驱动'),
        doc('frontend/request-auth', '请求层与会话同步'),
        doc('frontend/components', '通用组件与 CRUD 脚手架'),
        doc('frontend/permission-i18n', '前端权限与国际化'),
        doc('frontend/disabled-preferences', '禁用态规范与偏好设置'),
        doc('frontend/plugin-ui', '插件前端扩展机制'),
      ],
    },
  ],
  plugin: [
    {
      type: 'category',
      label: '插件开发指南',
      collapsible: false,
      items: [
        doc('plugin/overview', '插件体系总览'),
        doc('plugin/quickstart', '插件开发快速上手'),
        doc('plugin/contract', '插件契约参考'),
        doc('plugin/migration', '插件数据库迁移'),
        doc('plugin/frontend', '插件前端接入'),
        doc('plugin/communication', '跨插件通信'),
        doc('plugin/package', '独立打包与交付'),
      ],
    },
  ],
  database: [
    {
      type: 'category',
      label: '数据库设计',
      collapsible: false,
      items: [
        doc('database/overview', '设计规范与总表清单'),
        doc('database/tables-core', '权限与租户表结构'),
        doc('database/tables-infra', '基础设施与插件表结构'),
        doc('database/migration', '数据库迁移机制'),
      ],
    },
  ],
  api: [
    {
      type: 'category',
      label: '接口文档',
      collapsible: false,
      items: [
        doc('api/convention', '接口通用规范'),
        doc('api/auth-rbac', '认证与权限接口'),
        doc('api/config-system', '配置与集成接口'),
        doc('api/ops-platform', '运维与平台接口'),
        doc('api/plugins', '业务插件接口'),
      ],
    },
  ],
  deploy: [
    {
      type: 'category',
      label: '部署运维',
      collapsible: false,
      items: [
        doc('deploy/docker', 'Docker Compose 一键部署'),
        doc('deploy/local-dev', '本地源码开发部署'),
        doc('deploy/k3s', 'K3s 生产环境部署'),
        doc('deploy/monitor', '监控告警与上线安全'),
      ],
    },
  ],
  faq: [
    {
      type: 'category',
      label: '常见问题',
      collapsible: false,
      items: [
        doc('faq/startup', '启动与数据库问题'),
        doc('faq/permission', '登录权限与插件问题'),
        doc('faq/develop', '二次开发问题'),
      ],
    },
  ],
};

export default sidebars;
