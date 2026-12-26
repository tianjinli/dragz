import { mkdirSync, writeFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '../static/diagrams');
mkdirSync(root, { recursive: true });

const esc = (s) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');

function box(x, y, w, h, title, lines = [], opts = {}) {
  const { fill = '#eff6ff', stroke = '#bfdbfe', color = '#1e3a8a', rx = 10, titleSize = 14 } = opts;
  const out = [`<rect x="${x}" y="${y}" width="${w}" height="${h}" rx="${rx}" fill="${fill}" stroke="${stroke}" stroke-width="1.2"/>`];
  if (lines.length === 0) {
    out.push(`<text x="${x + w / 2}" y="${y + h / 2 + 5}" text-anchor="middle" font-size="${titleSize}" font-weight="600" fill="${color}">${esc(title)}</text>`);
  } else {
    out.push(`<text x="${x + w / 2}" y="${y + 24}" text-anchor="middle" font-size="${titleSize}" font-weight="600" fill="${color}">${esc(title)}</text>`);
    lines.forEach((line, i) => {
      out.push(`<text x="${x + w / 2}" y="${y + 45 + i * 19}" text-anchor="middle" font-size="12" fill="#475569">${esc(line)}</text>`);
    });
  }
  return out.join('\n');
}

function arrow(x1, y1, x2, y2, label = '', opts = {}) {
  const { dashed = false, color = '#64748b', labelPos = 0.5, labelDy = -8 } = opts;
  const lx = x1 + (x2 - x1) * labelPos;
  const ly = y1 + (y2 - y1) * labelPos;
  return [
    `<line x1="${x1}" y1="${y1}" x2="${x2}" y2="${y2}" stroke="${color}" stroke-width="1.5" ${dashed ? 'stroke-dasharray="5,4"' : ''} marker-end="url(#arrowhead)"/>`,
    label ? `<rect x="${lx - label.length * 6.2 - 6}" y="${ly + labelDy - 12}" width="${label.length * 12.4 + 12}" height="20" rx="4" fill="#ffffff" opacity="0.94"/><text x="${lx}" y="${ly + labelDy + 2}" text-anchor="middle" font-size="11.5" fill="#334155">${esc(label)}</text>` : '',
  ].join('\n');
}

function groupLabel(x, y, text) {
  return `<text x="${x}" y="${y}" font-size="12" font-weight="600" fill="#64748b" letter-spacing="1">${esc(text)}</text>`;
}

function svg(width, height, body) {
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${width} ${height}" width="${width}" height="${height}" font-family="-apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Microsoft YaHei', sans-serif">
  <defs>
    <marker id="arrowhead" markerWidth="9" markerHeight="7" refX="8" refY="3.5" orient="auto">
      <polygon points="0 0, 9 3.5, 0 7" fill="#64748b"/>
    </marker>
  </defs>
  <rect width="${width}" height="${height}" fill="#ffffff" rx="12"/>
  ${body}
</svg>\n`;
}

// 1. Overview architecture
writeFileSync(resolve(root, 'overview-arch.svg'), svg(1100, 640, [
  groupLabel(40, 38, '接入层'),
  box(40, 52, 180, 74, '浏览器用户', ['管理后台 SPA / 个人中心']),
  box(310, 52, 250, 74, 'Nginx (admin-web)', ['静态资源 + CSP 安全头', '反向代理 /api 与 /api/ws']),
  groupLabel(650, 38, '后端进程（Go 1.26 · go-zero）'),
  box(650, 52, 200, 74, 'admin-api :5280', ['HTTP 路由 / 中间件链', 'RBAC · RLS 事务 · WS Hub'], { fill: '#eff6ff', stroke: '#93c5fd', color: '#1d4ed8' }),
  box(890, 52, 180, 74, 'jobs-runner', ['Cron 调度 + Leader 选举', 'Asynq 消费者 :8890'], { fill: '#f5f3ff', stroke: '#c4b5fd', color: '#5b21b6' }),
  arrow(220, 89, 310, 89),
  arrow(560, 89, 650, 89, 'REST / WebSocket'),

  groupLabel(40, 175, '共享中间件与数据基础设施'),
  box(110, 195, 290, 130, 'PostgreSQL 16', ['共享库 + tenant_id 行级隔离', 'FORCE ROW LEVEL SECURITY', 'dragz_app / dragz_migrate', 'dragz_platform (BYPASSRLS)'], { fill: '#f0fdf4', stroke: '#86efac', color: '#15803d' }),
  box(450, 195, 290, 130, 'Redis 7.4', ['限流计数器 / 角色与权限缓存', 'Refresh 相关状态 / OAuth state', 'WebSocket 跨副本 Pub/Sub', 'Asynq 任务队列与心跳'], { fill: '#fef2f2', stroke: '#fca5a5', color: '#b91c1c' }),
  box(790, 195, 260, 130, '插件运行时 plugincenter', ['sys_plugin 快照 + 5s Watch', '路由闸门：停用即 404', '菜单与按钮自动同步', '迁移 checksum 账本'], { fill: '#fffbeb', stroke: '#fcd34d', color: '#b45309' }),
  arrow(750, 126, 255, 195, 'pgx SQL'),
  arrow(780, 126, 595, 195, '缓存 / 限流'),
  arrow(980, 126, 960, 195, '', { dashed: true }),
  arrow(890, 108, 850, 108, ''),
  arrow(980, 195, 680, 270, '入队 / 消费', { labelPos: 0.45 }),

  groupLabel(40, 375, '外部能力（接口抽象，运行时配置）'),
  box(40, 395, 235, 105, '文件与对象存储', ['本地磁盘 local / S3 兼容', 'MinIO · 腾讯云 COS · AWS'], { fill: '#f8fafc', stroke: '#cbd5e1', color: '#334155' }),
  box(305, 395, 235, 105, '邮件 SMTP 服务', ['多账号配置 / 默认互斥', '邀请与验证码邮件模板'], { fill: '#f8fafc', stroke: '#cbd5e1', color: '#334155' }),
  box(570, 395, 235, 105, '短信网关', ['阿里云 · 腾讯云 · 自定义', '签名 + 模板变量顺序'], { fill: '#f8fafc', stroke: '#cbd5e1', color: '#334155' }),
  box(835, 395, 225, 105, '第三方身份源', ['微信/企微/钉钉/飞书', 'GitHub/Google/Apple 等'], { fill: '#f8fafc', stroke: '#cbd5e1', color: '#334155' }),
  arrow(700, 126, 160, 395, '', { dashed: true, labelPos: 0.25 }),
  arrow(735, 126, 420, 395, '', { dashed: true, labelPos: 0.25 }),
  arrow(775, 126, 690, 395, '', { dashed: true, labelPos: 0.25 }),
  arrow(820, 126, 940, 395, '', { dashed: true, labelPos: 0.25 }),

  groupLabel(40, 552, '内置编译期插件（backend/plugins/all/all.go）'),
  box(40, 565, 300, 56, 'system 系统核心（Builtin）', [], { fill: '#eff6ff', stroke: '#bfdbfe', color: '#1d4ed8' }),
  box(400, 565, 300, 56, 'notice 通知公告（可停用/卸载）', [], { fill: '#ecfdf5', stroke: '#6ee7b7', color: '#047857' }),
  box(760, 565, 300, 56, 'member 会员中心（NoUninstall）', [], { fill: '#f5f3ff', stroke: '#c4b5fd', color: '#6d28d9' }),
].join('\n')));

// 2. Plugin lifecycle
writeFileSync(resolve(root, 'plugin-lifecycle.svg'), svg(1080, 460, [
  groupLabel(30, 32, '插件生命周期（运行时开关只改数据库与快照；新增/删除插件代码必须重新编译）'),
  box(30, 80, 175, 92, '从未安装', ['源码编译进二进制', 'sys_plugin 尚无记录'], { fill: '#f8fafc', stroke: '#cbd5e1', color: '#334155' }),
  box(280, 80, 185, 92, '已安装 · 未启用', ['迁移已执行', 'installed_at 已盖章', '路由与菜单仍隐藏'], { fill: '#fffbeb', stroke: '#fcd34d', color: '#92400e' }),
  box(560, 80, 195, 92, '已启用（运行中）', ['迁移同步 + 菜单按钮同步', 'API 可访问 / 菜单可见', 'Runner 后台任务运行'], { fill: '#ecfdf5', stroke: '#6ee7b7', color: '#047857' }),
  box(855, 80, 195, 92, '已停用（数据保留）', ['Gate 拦截返回 404', '菜单 SQL 层裁剪', '不 DROP 任何业务表'], { fill: '#fef2f2', stroke: '#fca5a5', color: '#b91c1c' }),
  arrow(205, 126, 280, 126, '安装 Install', { labelDy: -10 }),
  arrow(465, 126, 560, 126, '启用 Enable', { labelDy: -10 }),
  arrow(755, 110, 855, 110, '停用 Disable', { labelDy: -10 }),
  arrow(855, 146, 755, 146, '重新启用', { labelDy: 18 }),
  arrow(855, 172, 205, 195, '卸载 Uninstall：DROP Meta.DropTables + 清理菜单/迁移/目录记录', { labelPos: 0.52, labelDy: 20 }),
  groupLabel(30, 235, '关键约束'),
  box(30, 252, 330, 165, 'Builtin 系统核心保护', ['system 插件 Builtin = true', '不可停用、不可卸载', '依赖缺失的内置插件启动直接失败', '普通插件依赖被停用会自动停用并记错'], { fill: '#eff6ff', stroke: '#bfdbfe', color: '#1e3a8a' }),
  box(390, 252, 330, 165, 'NoUninstall 保护（如 member）', ['可以停用（数据完整保留）', '禁止通过界面/接口卸载', '避免误删会员与积分流水资产', '卸载前必须先停用'], { fill: '#f5f3ff', stroke: '#c4b5fd', color: '#5b21b6' }),
  box(750, 252, 300, 165, '多副本收敛窗口', ['每副本内存快照 + 5s Watch', 'A 副本开关最迟 5s 在 B 副本生效', '权限变更通过 Redis epoch 广播', '依赖停用启动自检失败则非内置插件停用'], { fill: '#f8fafc', stroke: '#cbd5e1', color: '#334155' }),
].join('\n')));

// 3. Request middleware chain
writeFileSync(resolve(root, 'request-chain.svg'), svg(1160, 480, [
  groupLabel(24, 30, '受保护路由处理链（kernel/router.go 包装顺序：外层先执行）'),
  ...[
    ['Metrics + 安全响应头', '统计含 401/404', '#f8fafc', '#cbd5e1', '#334155'],
    ['Localize', '解析 Accept-Language', '#eff6ff', '#bfdbfe', '#1e3a8a'],
    ['HostTenant', 'Host → 租户上下文', '#eff6ff', '#bfdbfe', '#1e3a8a'],
    ['Gate', '插件停用 → 404', '#fef2f2', '#fca5a5', '#b91c1c'],
    ['Authenticate', 'Bearer JWT / token_version', '#eff6ff', '#bfdbfe', '#1e3a8a'],
    ['Tenant', '成员校验 + 开启事务', '#ecfdf5', '#6ee7b7', '#047857'],
  ].map(([t, l, f, s, c], i) => {
    const x = 20 + i * 190;
    return box(x, 52, 166, 74, t, [l], { fill: f, stroke: s, color: c, titleSize: 13 }) + (i < 5 ? arrow(x + 166, 89, x + 190, 89) : '');
  }).join('\n'),
  ...[
    ['RateLimit', 'Redis 固定窗口限流', '#fffbeb', '#fcd34d', '#92400e'],
    ['Audit', '审计上下文 / 脱敏快照', '#fffbeb', '#fcd34d', '#92400e'],
    ['Guard: 强制改密', 'must_change_password', '#f5f3ff', '#c4b5fd', '#5b21b6'],
    ['Guard: Platform', '平台运营身份校验', '#f5f3ff', '#c4b5fd', '#5b21b6'],
    ['Guard: Permission', 'Permission 或 AnyOf', '#f5f3ff', '#c4b5fd', '#5b21b6'],
    ['业务 Handler', 'logic → store → DBTX', '#ecfdf5', '#6ee7b7', '#047857'],
  ].map(([t, l, f, s, c], i) => {
    const x = 970 - i * 190;
    return box(x, 182, 166, 74, t, [l], { fill: f, stroke: s, color: c, titleSize: 13 }) + (i < 5 ? `<line x1="${x}" y1="219" x2="${x - 24}" y2="219" stroke="#64748b" stroke-width="1.5" marker-end="url(#arrowhead)"/>` : '');
  }).join('\n'),
  `<path d="M 1086 126 L 1086 219 L 970 219" fill="none" stroke="#64748b" stroke-width="1.5" marker-end="url(#arrowhead)"/>`,

  box(20, 312, 350, 130, '事务与数据库会话（Tenant 层创建）', ['SET LOCAL app.tenant_id / app.rls_bypass', '嵌套 BeginTx 自动转为 SAVEPOINT', '所有 SQL 通过 DBTX(ctx, db) 复用请求事务'], { fill: '#f0fdf4', stroke: '#86efac', color: '#15803d' }),
  box(405, 312, 350, 130, '提交与回滚规则', ['HTTP 状态 >= 500 或 panic → Rollback', '其余状态 → Commit，随后执行 AfterCommit', '业务拒绝（4xx）默认随请求提交业务落库'], { fill: '#f8fafc', stroke: '#cbd5e1', color: '#334155' }),
  box(790, 312, 350, 130, '审计与响应回传', ['AuditFinalizer 记录真实 commit/rollback 结论', 'Audit 在 Guard 外层：权限拒绝也可审计', '停用插件在认证前返回 404，与未知路径一致'], { fill: '#fffbeb', stroke: '#fcd34d', color: '#b45309' }),
  groupLabel(24, 468, '公开路由（Public: true）链：Metrics/安全头 → Localize → HostTenant → Gate → RateLimit → Handler（跳过认证、Tenant 事务、Audit 与 Guard）。'),
].join('\n')));

// 4. Multi-tenant RLS
writeFileSync(resolve(root, 'tenant-rls.svg'), svg(1080, 500, [
  groupLabel(30, 34, '共享库多租户隔离：行级安全（RLS）由数据库内核强制，不依赖应用 SQL 是否手写 tenant_id 条件'),
  box(30, 60, 310, 130, 'dragz_app（应用运行时）', ['NOSUPERUSER · NOBYPASSRLS', '仅 SELECT/INSERT/UPDATE/DELETE', '非生产校验生产环境若 BYPASSRLS 拒绝启动', 'HTTP 业务查询全部使用此连接'], { fill: '#eff6ff', stroke: '#93c5fd', color: '#1d4ed8' }),
  box(385, 60, 310, 130, 'dragz_migrate（结构所有者）', ['拥有表结构所有权 / DDL 权限', 'NOBYPASSRLS（仍受 FORCE RLS 约束）', '负责核心与插件迁移、Seed', '绝不暴露给业务 HTTP Handler'], { fill: '#f5f3ff', stroke: '#c4b5fd', color: '#5b21b6' }),
  box(740, 60, 310, 130, 'dragz_platform（平台跨租户）', ['BYPASSRLS 角色属性', '平台控制台 / 成员关系查询', '跨租户后台任务 / 广播通知', '仍需业务层显式传入目标 tenant_id'], { fill: '#fffbeb', stroke: '#fcd34d', color: '#92400e' }),

  box(160, 260, 760, 90, 'Tenant 中间件：每个受保护请求开启数据库事务并注入会话变量（SET LOCAL，事务结束自动失效）', [
    'SELECT set_config(\'app.tenant_id\', \'42\', true)      SELECT set_config(\'app.rls_bypass\', \'false\', true)',
  ], { fill: '#f8fafc', stroke: '#cbd5e1', color: '#1e293b', titleSize: 13.5 }),

  box(120, 405, 840, 72, '租户表策略（ENABLE + FORCE ROW LEVEL SECURITY，表所有者同样受约束）', [
    'CREATE POLICY tenant_isolation ON <table> USING (app_rls_bypass() OR tenant_id = app_current_tenant_id()) WITH CHECK (...)',
  ], { fill: '#ecfdf5', stroke: '#6ee7b7', color: '#047857', titleSize: 13 }),

  arrow(185, 190, 420, 260),
  arrow(540, 190, 540, 260, '', {}),
  arrow(895, 190, 700, 260, ''),
  arrow(540, 350, 540, 405),
].join('\n')));

// 5. OAuth flow
writeFileSync(resolve(root, 'oauth-flow.svg'), svg(1100, 560, [
  groupLabel(30, 32, '第三方社交登录与绑定流程（支持 GET 与 Apple form_post POST 回调，PKCE + nonce + state 三重校验）'),
  box(30, 60, 210, 64, '前端登录页', ['按厂商名渲染纯图标按钮'], { fill: '#f8fafc', stroke: '#cbd5e1', color: '#334155' }),
  box(300, 60, 250, 64, '1. GET /api/auth/oauth/:id/start', ['生成 state/nonce/verifier'], { fill: '#eff6ff', stroke: '#bfdbfe', color: '#1d4ed8' }),
  box(610, 60, 210, 64, '第三方授权页', ['微信/钉钉/GitHub/Google…'], { fill: '#f5f3ff', stroke: '#c4b5fd', color: '#5b21b6' }),
  box(875, 60, 200, 64, '2. 回调 callback', ['校验 state 常量时间比较'], { fill: '#eff6ff', stroke: '#bfdbfe', color: '#1d4ed8' }),
  arrow(240, 92, 300, 92),
  arrow(550, 92, 610, 92),
  arrow(820, 92, 875, 92),

  box(30, 185, 420, 120, '状态保护机制', ['加密 state 写入 HttpOnly Cookie，同时写 Redis 备份（TTL 600s）', '兼容 Apple response_mode=form_post 无 Cookie 场景', 'PKCE code_challenge / code_verifier + OIDC nonce 防重放'], { fill: '#fffbeb', stroke: '#fcd34d', color: '#92400e' }),

  box(540, 185, 535, 58, '3. 用 code + verifier 换取令牌并拉取外部资料（自定义 Endpoint 在非开发模式受限）', [], { fill: '#f8fafc', stroke: '#cbd5e1', color: '#334155' }),
  box(540, 262, 250, 72, '身份已绑定 sys_social_user', ['按 (provider_id, external_user_id)', '或同厂商 union_id 匹配'], { fill: '#ecfdf5', stroke: '#6ee7b7', color: '#047857' }),
  box(825, 262, 250, 72, '身份未绑定', ['生成一次性 bind token', '跳转 /auth/oauth-callback 绑定流程'], { fill: '#fef2f2', stroke: '#fca5a5', color: '#b91c1c' }),
  arrow(875, 124, 815, 185),

  box(540, 395, 250, 118, '4A. 一次性兑换码', ['写入 Redis oauth:exchange:<code>', '前端携带 code 调 exchange', '返回顶层 token + 身份摘要 identity'], { fill: '#ecfdf5', stroke: '#6ee7b7', color: '#047857' }),
  box(825, 395, 250, 118, '4B. 绑定本地账号', ['POST /api/auth/oauth/bind', '验证本地账号密码后建立绑定', '未配置网关/凭据时明确报错'], { fill: '#eff6ff', stroke: '#bfdbfe', color: '#1d4ed8' }),
  arrow(665, 334, 665, 395, '重定向 code'),
  arrow(950, 334, 950, 395, '携带 bind token'),
  box(30, 395, 420, 118, 'user_type 隔离与唯一启用约束', ['sys_social_provider.user_type = admin | member', '管理员登录只看 admin，C 端会员只看 member', '同一 (user_type, provider_type) 最多一条启用配置'], { fill: '#f5f3ff', stroke: '#c4b5fd', color: '#5b21b6' }),
].join('\n')));

// 6. RBAC model
writeFileSync(resolve(root, 'rbac-model.svg'), svg(1100, 500, [
  groupLabel(30, 34, 'RBAC 模型：权限码就是菜单按钮（sys_menu.type = button 且 code 即权限码），无第二棵权限树'),
  box(30, 62, 175, 76, 'sys_user', ['全局账号（跨租户共享）', 'is_super_admin 直通'], { fill: '#eff6ff', stroke: '#93c5fd', color: '#1d4ed8' }),
  box(250, 62, 185, 76, 'sys_tenant_member', ['租户内成员关系', '部门归属 / 成员状态'], { fill: '#eff6ff', stroke: '#bfdbfe', color: '#1d4ed8' }),
  box(480, 62, 175, 76, 'sys_user_role', ['用户-角色关联', '带 tenant_id 隔离'], { fill: '#f8fafc', stroke: '#cbd5e1', color: '#334155' }),
  box(700, 62, 175, 76, 'sys_role', ['角色 code / data_scope', 'is_system 内置保护'], { fill: '#f5f3ff', stroke: '#c4b5fd', color: '#5b21b6' }),
  box(915, 62, 160, 76, 'sys_role_menu', ['角色勾选菜单', '+ 按钮行授权'], { fill: '#f8fafc', stroke: '#cbd5e1', color: '#334155' }),
  arrow(205, 100, 250, 100),
  arrow(435, 100, 480, 100),
  arrow(655, 100, 700, 100),
  arrow(875, 100, 915, 100),

  box(700, 205, 375, 86, 'sys_menu 三类节点', ['directory 目录 · page 页面 · button 权限按钮', '路由声明 Permission → 启动自动同步 button 行'], { fill: '#ecfdf5', stroke: '#6ee7b7', color: '#047857' }),
  arrow(995, 138, 995, 205, '授权子集'),

  box(30, 205, 520, 86, 'Casbin 内存 Enforcer（四元组）', ['p = sub(roleID), dom(tenantID), obj(permissionCode), act("access")', '启动与授权变更时从 DB 全量重建；Redis 发布 epoch，其它副本 5s 内跟随重建'], { fill: '#fffbeb', stroke: '#fcd34d', color: '#92400e' }),
  arrow(700, 248, 550, 248, '加载策略'),

  groupLabel(30, 342, '数据权限（sys_role.data_scope，多角色取并集；超级管理员或任一角色为 0 则直通）'),
  ...[
    ['0 ALL', '全部数据'],
    ['1 SELF', '仅本人数据'],
    ['2 DEPT', '本部门 + 本人'],
    ['3 DEPT_AND_CHILDREN', '本部门及子部门 + 本人'],
    ['4 CUSTOM', 'sys_role_department 指定部门'],
  ].map(([a, b], i) => box(30 + i * 213, 360, 195, 92, a, [b], { fill: i === 0 ? '#eff6ff' : '#f8fafc', stroke: i === 0 ? '#93c5fd' : '#cbd5e1', color: i === 0 ? '#1d4ed8' : '#334155', titleSize: 12.5 })).join('\n'),
].join('\n')));

console.log('generated 6 diagrams in', root);
