import type {ReactNode} from 'react';
import Link from '@docusaurus/Link';
import Layout from '@theme/Layout';
import Heading from '@theme/Heading';
import styles from './index.module.css';

type SectionItem = {
  title: string;
  desc: string;
  to: string;
  tag: string;
  icon: string;
};

const sections: SectionItem[] = [
  {
    title: '新手入门',
    desc: '十分钟跑通系统：环境要求、一键部署、功能清单与菜单地图、目录结构与配置项详解。',
    to: '/guide/introduction',
    tag: '5 篇',
    icon: 'M12 3v18m9-9H3',
  },
  {
    title: '功能手册',
    desc: '用户、角色、菜单、部门岗位、租户套餐、字典配置、公告、存储、邮件短信、社交登录与会员中心。',
    to: '/features/overview',
    tag: '16 篇',
    icon: 'M4 5h16v5H4zm0 9h7v5H4zm11 0h5v5h-5z',
  },
  {
    title: '架构设计',
    desc: '内核与插件运行时、请求处理链与事务、认证会话安全、Casbin RBAC 与数据权限、RLS 多租户隔离。',
    to: '/architecture/overview',
    tag: '6 篇',
    icon: 'M12 3l9 5-9 5-9-5 9-5zm-9 9l9 5 9-5',
  },
  {
    title: '后端手册',
    desc: '开发规范、手写 CRUD 实战、gen-module 代码生成、sqlc 数据访问、错误码 i18n、定时任务与 CI 门禁。',
    to: '/backend/conventions',
    tag: '8 篇',
    icon: 'M8 6l-5 6 5 6m8-12l5 6-5 6m-3-14l-2 16',
  },
  {
    title: '前端手册',
    desc: '菜单驱动动态路由、请求拦截与多标签页会话同步、ResourceCrudPage 脚手架、权限码与插件 UI 扩展。',
    to: '/frontend/overview',
    tag: '7 篇',
    icon: 'M3 4h18v16H3zm0 4h18M7 12l-2 2 2 2m4 0h5',
  },
  {
    title: '插件开发',
    desc: '插件契约、生命周期与迁移引擎、前端组件与多语言接入、eventbus 跨插件通信、独立打包与组装交付。',
    to: '/plugin/overview',
    tag: '7 篇',
    icon: 'M9 3h6v4h4v6h-4v8H9v-8H5V7h4V3z',
  },
  {
    title: '数据库',
    desc: '命名与字段规范、三种数据库身份与 RLS、57 张运行时表结构字典、核心与插件双迁移台账机制。',
    to: '/database/overview',
    tag: '4 篇',
    icon: 'M12 3c4.97 0 8 1.34 8 3s-3.03 3-8 3-8-1.34-8-3 3.03-3 8-3zm-8 3v12c0 1.66 3.03 3 8 3s8-1.34 8-3V6',
  },
  {
    title: '接口文档',
    desc: '响应信封、业务错误码、限流与请求头，覆盖系统核心、notice 与 member 插件全部 225 条 HTTP 路由。',
    to: '/api/convention',
    tag: '5 篇',
    icon: 'M4 6h16M4 12h16M4 18h10',
  },
  {
    title: '部署运维',
    desc: 'Docker Compose 一键部署与端口冲突、本地源码开发、K3s 生产部署、Prometheus 指标与上线安全清单。',
    to: '/deploy/docker',
    tag: '4 篇',
    icon: 'M12 3c5 0 9 2.5 9 5.5v7C21 18.5 17 21 12 21s-9-2.5-9-5.5v-7C3 5.5 7 3 12 3zm-9 5.5c0 3 4 5.5 9 5.5s9-2.5 9-5.5',
  },
  {
    title: '常见问题',
    desc: '启动与数据库报错、system_oauth_audit 菜单缺失修复 SQL、登录权限与插件问题、二次开发 FAQ。',
    to: '/faq/startup',
    tag: '3 篇',
    icon: 'M12 21a9 9 0 100-18 9 9 0 000 18zm0-12v.01M9.5 9.5a2.5 2.5 0 015 .5c0 1.5-2.5 2-2.5 3',
  },
];

const highlights = [
  {
    title: '插件化内核与独立交付',
    details:
      '编译期插件契约声明路由、菜单、权限、迁移与审计目录；支持独立 zip / Git 仓库打包与构建期组装，运行时无损启停。',
    to: '/plugin/overview',
    linkText: '插件开发指南',
  },
  {
    title: '企业级 RBAC 与数据权限',
    details:
      '权限码即菜单按钮，启动自动同步；Casbin 四元组鉴权；支持全部 / 本人 / 本部门 / 本部门及以下 / 自定义部门五种数据范围。',
    to: '/architecture/rbac-datascope',
    linkText: '权限模型详解',
  },
  {
    title: 'PostgreSQL RLS 多租户隔离',
    details:
      '共享库 tenant_id 行级隔离，FORCE ROW LEVEL SECURITY + 三数据库身份连接；套餐版本快照、菜单边界、席位与存储配额。',
    to: '/architecture/multi-tenant',
    linkText: '多租户架构',
  },
  {
    title: '手写 CRUD 与代码生成实战',
    details:
      '从建表 RLS 迁移、原生 SQL 仓储与 Handler，到菜单、权限码、前端组件映射的完整落地步骤，也有 gen-module 提效工具。',
    to: '/backend/crud-tutorial',
    linkText: '进入开发实战',
  },
];

export default function Home(): ReactNode {
  return (
    <Layout
      title="dragz 开发手册"
      description="dragz 插件式多租户后台底座使用手册与开发指南：Go · go-zero · PostgreSQL RLS · React 19">
      <header className={styles.heroBanner}>
        <div className="container">
          <div className={styles.heroInner}>
            <div className={styles.heroLeft}>
              <div className={styles.badge}>官方文档 · 基于当前源码编写 · 共 65 篇专题</div>
              <Heading as="h1" className={styles.heroTitle}>
                dragz 插件式多租户后台底座
              </Heading>
              <p className={styles.heroSubtitle}>
                Go · go-zero · PostgreSQL（RLS 多租户） · React 19 · Ant Design 6
                <br />
                从十分钟跑通系统，到独立交付业务插件的一站式中文手册。
              </p>
              <div className={styles.buttons}>
                <Link className={styles.primaryBtn} to="/guide/quick-start">
                  快速开始 →
                </Link>
                <Link className={styles.secondaryBtn} to="/guide/introduction">
                  项目介绍
                </Link>
                <Link className={styles.secondaryBtn} to="/architecture/overview">
                  架构设计
                </Link>
              </div>
              <div className={styles.stackTags}>
                <span>go-zero</span>
                <span>Casbin RBAC</span>
                <span>PostgreSQL RLS</span>
                <span>Asynq 队列</span>
                <span>sqlc</span>
                <span>React 19</span>
                <span>Vite</span>
                <span>Ant Design 6</span>
              </div>
            </div>
            <div className={styles.heroRight}>
              <div className={styles.terminal}>
                <div className={styles.terminalBar}>
                  <span />
                  <span />
                  <span />
                  <em>快速启动（Linux / WSL2）</em>
                </div>
                <pre>
                  <code>{`# 一键构建前端并拉起全栈
bash deploy/scripts/up.sh

# 或仅起基础设施，源码热更后端
bash deploy/dev/infra.sh
cd backend && go run ./cmd/admin-api \\
  -f etc/admin-api.local.yaml`}</code>
                </pre>
                <div className={styles.terminalLinks}>
                  <div>
                    管理后台：<code>http://127.0.0.1:5279</code>
                  </div>
                  <div>
                    默认账号：<code>admin</code> / <code>Dragz123</code>（首次登录请改密）
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </header>

      <main>
        <section className={styles.statsBar}>
          <div className={`container ${styles.statsInner}`}>
            <div className={styles.statItem}>
              <strong>65</strong>
              <span>篇中文专题文档</span>
            </div>
            <div className={styles.statItem}>
              <strong>225</strong>
              <span>条后端路由说明</span>
            </div>
            <div className={styles.statItem}>
              <strong>57</strong>
              <span>张运行时数据表</span>
            </div>
            <div className={styles.statItem}>
              <strong>10</strong>
              <span>大完整栏目</span>
            </div>
          </div>
        </section>

        <section className={`container ${styles.section}`}>
          <Heading as="h2" className={styles.sectionTitle}>
            从哪里开始？
          </Heading>
          <p className={styles.sectionSub}>按你当前的角色选择对应栏目，右上角搜索框支持中英文全文检索（快捷键 Ctrl / Cmd + K）。</p>
          <div className={styles.grid}>
            {sections.map((s) => (
              <Link key={s.to} to={s.to} className={styles.card}>
                <div className={styles.cardHeader}>
                  <span className={styles.iconWrap}>
                    <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round">
                      <path d={s.icon} />
                    </svg>
                  </span>
                  <span className={styles.cardTag}>{s.tag}</span>
                </div>
                <Heading as="h3" className={styles.cardTitle}>
                  {s.title}
                </Heading>
                <p className={styles.cardDesc}>{s.desc}</p>
                <span className={styles.cardMore}>进入栏目 →</span>
              </Link>
            ))}
          </div>
        </section>

        <section className={`container ${styles.section}`}>
          <Heading as="h2" className={styles.sectionTitle}>
            核心能力
          </Heading>
          <div className={styles.highlightGrid}>
            {highlights.map((h) => (
              <div key={h.title} className={styles.highlightCard}>
                <Heading as="h3">{h.title}</Heading>
                <p>{h.details}</p>
                <Link to={h.to} className={styles.highlightLink}>
                  {h.linkText} →
                </Link>
              </div>
            ))}
          </div>
        </section>

        <section className={`container ${styles.section}`}>
          <div className={styles.archBox}>
            <div className={styles.archText}>
              <Heading as="h2">一张图看懂系统分层</Heading>
              <p>
                React 19 管理端通过菜单驱动路由与统一请求层调用 go-zero HTTP 服务；后端以内核契约加载插件，经权限守卫、RLS 租户上下文与审计中间件访问 PostgreSQL，异步任务与实时推送分别走 Asynq 与 WebSocket。
              </p>
              <Link className="button button--primary button--lg" to="/architecture/overview">
                查看架构设计详情 →
              </Link>
            </div>
            <Link to="/architecture/overview" className={styles.archImgWrap}>
              <img src="/diagrams/overview-arch.svg" alt="dragz 总体架构图" loading="lazy" />
            </Link>
          </div>
        </section>
      </main>
    </Layout>
  );
}
