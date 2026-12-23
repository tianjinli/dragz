package httpapi

import (
	"net/http"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/pkg/ctxkey"
	apierrors "dragz-admin/backend/internal/pkg/errors"
	"dragz-admin/backend/internal/plugin"
)

// Routes is the declarative route table of the system module.
//
// P0: handlers still live in this package; plugins/system re-exports these
// declarations. P6 moves the handlers here wholesale.
func Routes() []plugin.Route {
	return []plugin.Route{
		// ---- public ----
		{Method: http.MethodPost, Path: "/api/auth/login", Public: true, RateLimit: loginRateLimit, AuditModule: "auth.session", AuditAction: "login", Handler: loginHandler},
		{Method: http.MethodGet, Path: "/api/auth/captcha", Public: true, RateLimit: loginRateLimit, Handler: captchaIssueHandler},
		{Method: http.MethodGet, Path: "/api/auth/login-challenge", Public: true, Handler: loginChallengeHandler},
		{Method: http.MethodPost, Path: "/api/auth/refresh", Public: true, RateLimit: 60, AuditModule: "auth.session", AuditAction: "refresh", Handler: refreshHandler},
		// Cookie-based: must stay public so an expired access token still ends the session.
		{Method: http.MethodPost, Path: "/api/auth/logout", Public: true, AuditModule: "auth.session", AuditAction: "logout", Handler: logoutHandler},
		{Method: http.MethodGet, Path: "/api/auth/providers", Public: true, Handler: publicAuthProvidersHandler},
		{Method: http.MethodGet, Path: "/api/auth/oauth/:id/start", Public: true, RateLimit: loginRateLimit, Handler: startOAuthHandler},
		{Method: http.MethodGet, Path: "/api/auth/oauth/:id/callback", Public: true, RateLimit: loginRateLimit, Handler: oauthCallbackHandler},
		{Method: http.MethodPost, Path: "/api/auth/oauth/exchange", Public: true, RateLimit: loginRateLimit, AuditModule: "auth.session", AuditAction: "login", Handler: exchangeOAuthHandler},
		{Method: http.MethodGet, Path: "/api/health", Public: true, Handler: healthHandlerAdapter},
		{Method: http.MethodGet, Path: "/api/ready", Public: true, Handler: readyHandler},
		// Prometheus scrape, same exposure model as /api/health: read by a
		// scraper on the internal network, and answering 404 unless
		// metrics.enabled is on.
		{Method: http.MethodGet, Path: "/api/metrics", Public: true, Handler: metricsHandler},
		{Method: http.MethodGet, Path: "/api/system/files/:id/content", Public: true, Handler: publicFileContentHandler},

		// ---- auth / profile (login only; no permission codes) ----
		{Method: http.MethodGet, Path: "/api/auth/profile", Handler: profileHandler},
		{Method: http.MethodPut, Path: "/api/auth/profile", AuditModule: "auth.profile", AuditAction: "update", Handler: updateProfileHandler},
		// Avatar upload stays login-only so 个人中心 never needs system:file:upload.
		{Method: http.MethodPost, Path: "/api/auth/avatar", AuditModule: "auth.profile", AuditAction: "upload", Handler: uploadAvatarHandler},
		{Method: http.MethodPost, Path: "/api/auth/contact/send-code", AuditModule: "auth.contact", AuditAction: "execute", Handler: sendContactCodeHandler},
		{Method: http.MethodPut, Path: "/api/auth/email", AuditModule: "auth.contact", AuditAction: "change_email", Handler: updateEmailHandler},
		{Method: http.MethodPut, Path: "/api/auth/mobile", AuditModule: "auth.contact", AuditAction: "change_mobile", Handler: updateMobileHandler},
		{Method: http.MethodPost, Path: "/api/auth/change-password", AuditModule: "auth.password", AuditAction: "change_password", Handler: changePasswordHandler},
		{Method: http.MethodPost, Path: "/api/auth/verify-password", AuditModule: "auth.password", AuditAction: "execute", Handler: verifyPasswordHandler},
		{Method: http.MethodGet, Path: "/api/auth/codes", Handler: permissionCodesHandler},
		{Method: http.MethodGet, Path: "/api/auth/menus", Handler: menusHandler},
		{Method: http.MethodGet, Path: "/api/dashboard", Handler: dashboardHandler},
		// SPA page-enter beacon for workbench PV/UV. Login-only, no audit row
		// (high volume; not an operator action).
		{Method: http.MethodPost, Path: "/api/analytics/page-view", Audit: boolPtr(false), Handler: recordPageViewHandler},

		// ---- users (platform console) ----
		// sys_user is one global account shared by every tenant, and the
		// handlers behind these routes act on it as a platform operator:
		// allTenants lists accounts across tenants, DeleteUser refuses until
		// every membership is gone, and the detail carries the tenants where
		// the account is an administrator. Platform:true states that ownership
		// in the guard instead of leaving it to whichever menu happens to be
		// granted. Tenant-side people management lives under /api/tenant/members.
		{Method: http.MethodGet, Path: "/api/system/users", Platform: true, Permission: "system:user:query", Handler: listUsersHandler},
		{Method: http.MethodGet, Path: "/api/system/users/:id", Platform: true, Permission: "system:user:detail", Handler: getUserHandler},
		{Method: http.MethodPost, Path: "/api/system/users", Platform: true, Permission: "system:user:create", Handler: createUserHandler},
		{Method: http.MethodPut, Path: "/api/system/users/:id", Platform: true, Permission: "system:user:update", Handler: updateUserHandler},
		{Method: http.MethodPut, Path: "/api/system/users/:id/enabled", Platform: true, Permission: "system:user:status", Handler: updateUserStatusHandler},
		{Method: http.MethodDelete, Path: "/api/system/users/:id", Platform: true, Permission: "system:user:delete", Handler: deleteUserHandler},
		{Method: http.MethodPost, Path: "/api/system/users/:id/reset-password", Platform: true, Permission: "system:user:reset-password", Handler: resetUserPasswordHandler},
		{Method: http.MethodPost, Path: "/api/system/users/:id/logout", Platform: true, Permission: "system:user:force-logout", Handler: forceLogoutUserHandler},
		{Method: http.MethodDelete, Path: "/api/system/users/:id/social-bindings/:bindingId", Platform: true, Permission: "system:user:social-unbind", MenuName: "解绑社交账号", Handler: unbindUserSocialBindingHandler},

		// ---- departments ----
		{Method: http.MethodGet, Path: "/api/system/departments", Permission: "system:department:query", Handler: listDepartmentsHandler},
		{Method: http.MethodPost, Path: "/api/system/departments", Permission: "system:department:create", Handler: createDepartmentHandler},
		{Method: http.MethodPut, Path: "/api/system/departments/:id", Permission: "system:department:update", Handler: updateDepartmentHandler},
		{Method: http.MethodPut, Path: "/api/system/departments/:id/enabled", Permission: "system:department:status", Handler: updateDepartmentStatusHandler},
		{Method: http.MethodDelete, Path: "/api/system/departments/:id", Permission: "system:department:delete", Handler: deleteDepartmentHandler},

		// ---- positions ----
		{Method: http.MethodGet, Path: "/api/system/positions", Permission: "system:position:query", Handler: listPositionsHandler},
		{Method: http.MethodPost, Path: "/api/system/positions", Permission: "system:position:create", Handler: createPositionHandler},
		{Method: http.MethodPut, Path: "/api/system/positions/:id", Permission: "system:position:update", Handler: updatePositionHandler},
		{Method: http.MethodPut, Path: "/api/system/positions/:id/enabled", Permission: "system:position:status", Handler: updatePositionStatusHandler},
		{Method: http.MethodDelete, Path: "/api/system/positions/:id", Permission: "system:position:delete", Handler: deletePositionHandler},

		// ---- roles ----
		{Method: http.MethodGet, Path: "/api/system/roles", Permission: "system:role:query", Handler: listRolesHandler},
		{Method: http.MethodPost, Path: "/api/system/roles", Permission: "system:role:create", Handler: createRoleHandler},
		{Method: http.MethodPut, Path: "/api/system/roles/:id", Permission: "system:role:update", Handler: updateRoleHandler},
		{Method: http.MethodPut, Path: "/api/system/roles/:id/enabled", Permission: "system:role:status", Handler: updateRoleStatusHandler},
		{Method: http.MethodDelete, Path: "/api/system/roles/:id", Permission: "system:role:delete", Handler: deleteRoleHandler},
		{Method: http.MethodGet, Path: "/api/system/roles/:id/grants", Permission: "system:role:grants", Handler: getRoleGrantsHandler},
		{Method: http.MethodPut, Path: "/api/system/roles/:id/grants", Permission: "system:role:grant", Handler: saveRoleGrantsHandler},

		// ---- menus ----
		// The list is read by two audiences: the platform menu manager (all
		// rows) and the tenant role editor, which needs the plan-bounded tree
		// to pick grants. The handler bounds a non-superadmin caller already,
		// so the write operations are Platform-gated while the read stays open
		// to system:role:query. Without the second code the tenant role drawer
		// has no tree to render at all.
		{Method: http.MethodGet, Path: "/api/system/menus", AnyOf: []string{"system:menu:query", "system:role:query"}, Handler: listMenuResourcesHandler},
		{Method: http.MethodPost, Path: "/api/system/menus", Platform: true, Permission: "system:menu:manage", Handler: createMenuHandler},
		{Method: http.MethodPut, Path: "/api/system/menus/:id", Platform: true, Permission: "system:menu:update", Handler: updateMenuHandler},
		{Method: http.MethodPut, Path: "/api/system/menus/:id/enabled", Platform: true, Permission: "system:menu:status", Handler: updateMenuStatusHandler},
		{Method: http.MethodPut, Path: "/api/system/menus/:id/visible", Platform: true, Permission: "system:menu:visible", Handler: updateMenuVisibleHandler},
		{Method: http.MethodDelete, Path: "/api/system/menus/:id", Platform: true, Permission: "system:menu:delete", Handler: deleteMenuHandler},

		// ---- configs / providers / storage ----
		{Method: http.MethodGet, Path: "/api/system/configs", Platform: true, Permission: "system:config:query", MenuCode: "system_config_website", Handler: listConfigsHandler},
		{Method: http.MethodPut, Path: "/api/system/configs/:key", Platform: true, Permission: "system:config:update", MenuCode: "system_config_website", Handler: updateConfigHandler},
		{Method: http.MethodGet, Path: "/api/system/auth-providers", Platform: true, Permission: "system:config:auth-provider", MenuCode: "system_config_oauth", Handler: listAuthProvidersHandler},
		{Method: http.MethodPost, Path: "/api/system/auth-providers", Platform: true, Permission: "system:config:auth-provider:create", MenuCode: "system_config_oauth", Handler: createAuthProviderHandler},
		{Method: http.MethodPut, Path: "/api/system/auth-providers/:id", Platform: true, Permission: "system:config:auth-provider:update", MenuCode: "system_config_oauth", Handler: updateAuthProviderHandler},
		{Method: http.MethodPut, Path: "/api/system/auth-providers/:id/enabled", Platform: true, Permission: "system:config:auth-provider:status", MenuCode: "system_config_oauth", Handler: updateAuthProviderStatusHandler},
		{Method: http.MethodDelete, Path: "/api/system/auth-providers/:id", Platform: true, Permission: "system:config:auth-provider:delete", MenuCode: "system_config_oauth", Handler: deleteAuthProviderHandler},
		{Method: http.MethodGet, Path: "/api/system/storage-configs", Platform: true, Permission: "system:config:storage", MenuCode: "system_config_storage", Handler: listStorageConfigsHandler},
		{Method: http.MethodPost, Path: "/api/system/storage-configs", Platform: true, Permission: "system:config:storage:create", MenuCode: "system_config_storage", Handler: createStorageConfigHandler},
		{Method: http.MethodPut, Path: "/api/system/storage-configs/:id", Platform: true, Permission: "system:config:storage:update", MenuCode: "system_config_storage", Handler: updateStorageConfigHandler},
		{Method: http.MethodPut, Path: "/api/system/storage-configs/:id/enabled", Platform: true, Permission: "system:config:storage:status", MenuCode: "system_config_storage", Handler: updateStorageConfigStatusHandler},
		{Method: http.MethodPut, Path: "/api/system/storage-configs/:id/default", Platform: true, Permission: "system:config:storage:default", MenuCode: "system_config_storage", Handler: setDefaultStorageConfigHandler},
		{Method: http.MethodDelete, Path: "/api/system/storage-configs/:id", Platform: true, Permission: "system:config:storage:delete", MenuCode: "system_config_storage", Handler: deleteStorageConfigHandler},
		{Method: http.MethodPost, Path: "/api/system/storage-configs/:id/test", Platform: true, Permission: "system:config:storage:test", AuditAction: "execute", MenuCode: "system_config_storage", Handler: testStorageConfigHandler},

		// ---- mail configs (entity-backed SMTP accounts) ----
		{Method: http.MethodGet, Path: "/api/system/mail-configs", Platform: true, Permission: "system:config:mail", MenuCode: "system_config_mail", Handler: listMailConfigsHandler},
		{Method: http.MethodPost, Path: "/api/system/mail-configs", Platform: true, Permission: "system:config:mail:create", MenuCode: "system_config_mail", Handler: createMailConfigHandler},
		{Method: http.MethodPut, Path: "/api/system/mail-configs/:id", Platform: true, Permission: "system:config:mail:update", MenuCode: "system_config_mail", Handler: updateMailConfigHandler},
		{Method: http.MethodPut, Path: "/api/system/mail-configs/:id/enabled", Platform: true, Permission: "system:config:mail:status", MenuCode: "system_config_mail", Handler: updateMailConfigStatusHandler},
		{Method: http.MethodPut, Path: "/api/system/mail-configs/:id/default", Platform: true, Permission: "system:config:mail:default", MenuCode: "system_config_mail", Handler: setDefaultMailConfigHandler},
		{Method: http.MethodDelete, Path: "/api/system/mail-configs/:id", Platform: true, Permission: "system:config:mail:delete", MenuCode: "system_config_mail", Handler: deleteMailConfigHandler},

		// ---- dictionaries ----
		{Method: http.MethodGet, Path: "/api/system/dictionaries", Platform: true, Permission: "system:dict:query", Handler: listDictionaryTypesHandler},
		{Method: http.MethodPost, Path: "/api/system/dictionaries", Platform: true, AnyOf: []string{"system:dict:create", "system:dict:manage"}, Handler: createDictionaryTypeHandler},
		{Method: http.MethodPut, Path: "/api/system/dictionaries/:id", Platform: true, AnyOf: []string{"system:dict:update", "system:dict:manage"}, Handler: updateDictionaryTypeHandler},
		{Method: http.MethodDelete, Path: "/api/system/dictionaries/:id", Platform: true, AnyOf: []string{"system:dict:delete", "system:dict:manage"}, Handler: deleteDictionaryTypeHandler},
		{Method: http.MethodGet, Path: "/api/system/dictionaries/:id/items", Platform: true, Permission: "system:dict:item:query", Handler: listDictionaryItemsHandler},
		{Method: http.MethodPost, Path: "/api/system/dictionaries/:id/items", Platform: true, AnyOf: []string{"system:dict:item:create", "system:dict:manage"}, Handler: createDictionaryItemHandler},
		{Method: http.MethodPut, Path: "/api/system/dictionary-items/:id", Platform: true, AnyOf: []string{"system:dict:item:update", "system:dict:manage"}, Handler: updateDictionaryItemHandler},
		{Method: http.MethodDelete, Path: "/api/system/dictionary-items/:id", Platform: true, AnyOf: []string{"system:dict:item:delete", "system:dict:manage"}, Handler: deleteDictionaryItemHandler},
		{Method: http.MethodGet, Path: "/api/system/dictionary-values/:code", Handler: dictionaryItemsByCodeHandler},

		// ---- notices ----
		{Method: http.MethodGet, Path: "/api/system/notices", Permission: "system:notice:query", Handler: listNoticesHandler},
		// Audience picker: ids and labels only, under the notice permission so a
		// notice manager needs no user/department/role access.
		{Method: http.MethodGet, Path: "/api/system/notice-targets", Permission: "system:notice:targets", Handler: listNoticeTargetsHandler},
		{Method: http.MethodGet, Path: "/api/system/notices/:id", Permission: "system:notice:detail", Handler: getNoticeHandler},
		{Method: http.MethodPost, Path: "/api/system/notices", Permission: "system:notice:manage", Handler: createNoticeHandler},
		{Method: http.MethodPut, Path: "/api/system/notices/:id", Permission: "system:notice:update", Handler: updateNoticeHandler},
		{Method: http.MethodPost, Path: "/api/system/notices/:id/publish", Permission: "system:notice:publish", AuditAction: "publish", Handler: publishNoticeHandler},
		{Method: http.MethodPost, Path: "/api/system/notices/:id/revoke", Permission: "system:notice:revoke", AuditAction: "revoke", Handler: revokeNoticeHandler},
		{Method: http.MethodDelete, Path: "/api/system/notices/:id", Permission: "system:notice:delete", Handler: deleteNoticeHandler},
		{Method: http.MethodGet, Path: "/api/system/my-notices", Handler: listMyNoticesHandler},
		{Method: http.MethodGet, Path: "/api/system/my-notices/:id", Handler: getMyNoticeHandler},
		{Method: http.MethodPost, Path: "/api/system/my-notices/:id/read", AuditModule: "system.notice", AuditAction: "update", Handler: markNoticeReadHandler},

		// ---- files ----
		{Method: http.MethodGet, Path: "/api/system/files", Permission: "system:file:query", Handler: listFilesHandler},
		{Method: http.MethodGet, Path: "/api/system/files/:id", Permission: "system:file:detail", Handler: getFileHandler},
		{Method: http.MethodPost, Path: "/api/system/files/upload", Permission: "system:file:upload", Handler: uploadFileHandler},
		{Method: http.MethodPost, Path: "/api/system/files/upload-url", Permission: "system:file:upload-url", Handler: uploadURLFileHandler},
		{Method: http.MethodPut, Path: "/api/system/files/:id/name", Permission: "system:file:rename", AuditAction: "update", Handler: renameFileHandler},
		{Method: http.MethodGet, Path: "/api/system/files/:id/download", Permission: "system:file:download", Handler: downloadFileHandler},
		{Method: http.MethodDelete, Path: "/api/system/files/:id", Permission: "system:file:delete", Handler: deleteFileHandler},
		{Method: http.MethodPost, Path: "/api/system/files/:id/references", Permission: "system:file:reference", Handler: addFileReferenceHandler},
		{Method: http.MethodDelete, Path: "/api/system/file-references/:id", Permission: "system:file:delete-reference", Handler: deleteFileReferenceHandler},

		// ---- sessions ----
		// GET lists one row per account; ?userId= scopes to that account's tokens.
		{Method: http.MethodGet, Path: "/api/system/sessions", Permission: "system:session:manage", MenuCode: "system_online", Handler: listSessionsHandler},
		{Method: http.MethodPost, Path: "/api/system/sessions/revoke-batch", Permission: "system:session:revoke-batch", MenuCode: "system_online", AuditAction: "batch_delete", Handler: revokeSessionsBatchHandler},
		{Method: http.MethodPost, Path: "/api/system/sessions/by-user/:id/revoke", Permission: "system:session:revoke-user", MenuCode: "system_online", MenuName: "强制用户下线", AuditAction: "force_logout", Handler: revokeUserSessionsHandler},
		{Method: http.MethodPost, Path: "/api/system/sessions/:id/revoke", Permission: "system:session:revoke", MenuCode: "system_online", MenuName: "撤销会话", AuditAction: "force_logout", Handler: revokeSessionHandler},

		// ---- logs ----
		{Method: http.MethodGet, Path: "/api/system/logs/login", Permission: "system:login-log:query", Handler: listLoginLogsHandler},
		{Method: http.MethodGet, Path: "/api/system/logs/operation", Permission: "system:operation-log:query", Handler: listOperationLogsHandler},
		{Method: http.MethodGet, Path: "/api/system/logs/operation/options", Permission: "system:operation-log:options", Handler: operationLogOptionsHandler},
		{Method: http.MethodGet, Path: "/api/system/logs/oauth", Permission: "system:oauth-audit:query", MenuCode: "system_oauth_audit", MenuName: "查询绑定日志", Handler: listSocialBindLogsHandler},

		// ---- jobs ----
		{Method: http.MethodGet, Path: "/api/system/jobs", Platform: true, Permission: "system:job:manage", Handler: listJobsHandler},
		{Method: http.MethodGet, Path: "/api/system/jobs/status", Platform: true, Permission: "system:job:runtime", Handler: jobRuntimeStatusHandler},
		{Method: http.MethodPost, Path: "/api/system/jobs", Platform: true, Permission: "system:job:create", Handler: createJobHandler},
		{Method: http.MethodPut, Path: "/api/system/jobs/:id", Platform: true, Permission: "system:job:update", Handler: updateJobHandler},
		{Method: http.MethodDelete, Path: "/api/system/jobs/:id", Platform: true, Permission: "system:job:delete", Handler: deleteJobHandler},
		{Method: http.MethodPost, Path: "/api/system/jobs/:id/run", Platform: true, Permission: "system:job:run", Handler: runJobHandler},
		{Method: http.MethodGet, Path: "/api/system/jobs/:id/logs", Platform: true, Permission: "system:job-log:query", MenuCode: "system_job_log", Handler: listJobLogsHandler},

		// ---- plugin center ----
		// Appended at the end on purpose: routes.golden stays append-only.
		{Method: http.MethodGet, Path: "/api/system/plugins", Platform: true, Permission: "system:plugin:query", Handler: listPluginsHandler},
		{Method: http.MethodPut, Path: "/api/system/plugins/:id/enabled", Platform: true, Permission: "system:plugin:manage", Handler: updatePluginStatusHandler},
		// Destructive: drops the plugin's tables.
		{Method: http.MethodDelete, Path: "/api/system/plugins/:id", Platform: true, Permission: "system:plugin:uninstall", Handler: uninstallPluginHandler},
		// Install runs migrations and stamps installed_at without enabling.
		{Method: http.MethodPost, Path: "/api/system/plugins/:id/install", Platform: true, Permission: "system:plugin:install", Handler: installPluginHandler},

		// ---- message center ----
		// Appended after the plugin routes so routes.golden stays append-only
		// for everything that already shipped. The WebSocket route is public
		// on purpose: browsers cannot set Authorization on the upgrade, so
		// wsHandler validates ?token= itself and skips the Bearer middleware.
		{Method: http.MethodGet, Path: "/api/system/my-notifications", Handler: listMyNotificationsHandler},
		{Method: http.MethodPost, Path: "/api/system/my-notifications/read-all", AuditModule: "system.notice", AuditAction: "update", Handler: markAllNotificationsReadHandler},
		{Method: http.MethodPost, Path: "/api/system/my-notifications/:id/read", AuditModule: "system.notice", AuditAction: "update", Handler: markNotificationReadHandler},
		{Method: http.MethodPost, Path: "/api/system/notifications/test", Permission: "system:notification:test", MenuCode: "system_notice", MenuName: "发送测试通知", AuditModule: "system.notice", AuditAction: "execute", Handler: testNotificationHandler},
		{Method: http.MethodGet, Path: "/api/ws", Public: true, Handler: wsHandler},

		// Login-only: reissue access for a tenant the caller belongs to, rotating
		// the current refresh session so switches do not pile up live tokens.
		{Method: http.MethodPost, Path: "/api/auth/switch-tenant", AuditModule: "auth.session", AuditAction: "switch_tenant", Handler: switchTenantHandler},

		// Platform operator console. requirePlatform still gates the whole
		// group; Permission declares the button node the startup sync creates
		// so tenant/plan actions are manageable from the menu tree.
		{Method: http.MethodGet, Path: "/api/platform/tenants", Platform: true, Permission: "platform:tenant:query", MenuCode: "platform_tenants", Handler: listPlatformTenantsHandler},
		{Method: http.MethodPost, Path: "/api/platform/tenants", Platform: true, Permission: "platform:tenant:create", MenuCode: "platform_tenants", AuditPermission: "platform", Handler: createPlatformTenantHandler},
		{Method: http.MethodPut, Path: "/api/platform/tenants/:id/enabled", Platform: true, Permission: "platform:tenant:update", MenuCode: "platform_tenants", AuditPermission: "platform", Handler: updatePlatformTenantStatusHandler},
		{Method: http.MethodGet, Path: "/api/platform/plans", Platform: true, Permission: "platform:plan:query", MenuCode: "platform_plans", Handler: listPlatformPlansHandler},
		{Method: http.MethodPut, Path: "/api/platform/tenants/:id/subscription", Platform: true, Permission: "platform:tenant:subscription", MenuCode: "platform_tenants", AuditPermission: "platform", Handler: updatePlatformSubscriptionHandler},
		{Method: http.MethodPost, Path: "/api/platform/tenants/:id/impersonate", Platform: true, Permission: "platform:tenant:manage", MenuCode: "platform_tenants", AuditPermission: "platform", AuditAction: "impersonate", Handler: impersonatePlatformTenantHandler},
		{Method: http.MethodPost, Path: "/api/platform/impersonations/:id/revoke", Platform: true, Permission: "platform:tenant:revoke-impersonation", MenuCode: "platform_tenants", AuditPermission: "platform", AuditAction: "revoke_impersonation", Handler: revokeImpersonationHandler},
		{Method: http.MethodPost, Path: "/api/platform/plans", Platform: true, Permission: "platform:plan:create", MenuCode: "platform_plans", AuditPermission: "platform", Handler: createPlatformPlanHandler},
		{Method: http.MethodPut, Path: "/api/platform/plans/:id", Platform: true, Permission: "platform:plan:update", MenuCode: "platform_plans", AuditPermission: "platform", Handler: updatePlatformPlanHandler},
		{Method: http.MethodPut, Path: "/api/platform/plans/:id/enabled", Platform: true, Permission: "platform:plan:status", MenuCode: "platform_plans", AuditPermission: "platform", Handler: updatePlatformPlanStatusHandler},
		// Public: the login page reads the host tenant before anyone signs in.
		{Method: http.MethodGet, Path: "/api/auth/tenant-context", Public: true, Handler: tenantContextHandler},
		{Method: http.MethodPut, Path: "/api/platform/tenants/:id/slug", Platform: true, Permission: "platform:tenant:slug", MenuCode: "platform_tenants", AuditPermission: "platform", Handler: setPlatformTenantSlugHandler},
		{Method: http.MethodGet, Path: "/api/platform/tenants/:id/domains", Platform: true, Permission: "platform:tenant:domains", MenuCode: "platform_tenants", Handler: listPlatformTenantDomainsHandler},
		{Method: http.MethodPost, Path: "/api/platform/tenants/:id/domains", Platform: true, Permission: "platform:tenant:add-domain", MenuCode: "platform_tenants", AuditPermission: "platform", Handler: addPlatformTenantDomainHandler},
		{Method: http.MethodPost, Path: "/api/platform/tenants/:id/domains/:domainId/verify", Platform: true, Permission: "platform:tenant:verify-domain", MenuCode: "platform_tenants", AuditPermission: "platform", Handler: verifyPlatformTenantDomainHandler},
		{Method: http.MethodDelete, Path: "/api/platform/tenants/:id/domains/:domainId", Platform: true, Permission: "platform:tenant:remove-domain", MenuCode: "platform_tenants", AuditPermission: "platform", Handler: removePlatformTenantDomainHandler},

		// ---- self-service signup ----
		// Public by design: the whole point is that nobody has an account yet.
		// Registration is hard-disabled in the handler; enable it there when
		// the deployment needs open signup. The limiter keeps any future
		// signup flood from creating tenants in bulk.
		{Method: http.MethodGet, Path: "/api/auth/signup-status", Public: true, Handler: signupStatusHandler},
		{Method: http.MethodPost, Path: "/api/auth/register", Public: true, RateLimit: 5, AuditModule: "auth.register", AuditAction: "create", Handler: registerHandler},

		// Invitation links are resolved before the visitor signs in, so the page
		// can name the tenant they are joining. Accepting needs a session: the
		// account is what the membership is attached to.
		{Method: http.MethodGet, Path: "/api/auth/invites/:token", Public: true, RateLimit: sensitiveRateLimit, Handler: invitePreviewHandler},
		{Method: http.MethodPost, Path: "/api/auth/invites/:token/register", Public: true, RateLimit: sensitiveRateLimit, AuditModule: "auth.register", AuditAction: "create", Handler: registerInviteHandler},
		{Method: http.MethodPost, Path: "/api/auth/invites/:token/accept", RateLimit: sensitiveRateLimit, AuditModule: "system.member", AuditAction: "create", Handler: acceptInviteHandler},

		// ---- tenant membership ----
		// Membership has its own page under 平台管理 (system_member): a member
		// is a global account with a tenant-scoped membership row, an invitation,
		// a role set and a seat. Hanging these buttons under the user page would
		// let a tenant administrator grant "invite" to someone who cannot see the
		// member list.
		{Method: http.MethodGet, Path: "/api/tenant/members", Permission: "system:member:query", MenuCode: "system_member", Handler: listMembersHandler},
		{Method: http.MethodPut, Path: "/api/tenant/members/:id", Permission: "system:member:update", MenuCode: "system_member", Handler: updateMemberHandler},
		{Method: http.MethodDelete, Path: "/api/tenant/members/:id", Permission: "system:member:delete", MenuCode: "system_member", Handler: removeMemberHandler},
		// 邀请记录 (system_invite) is its own audit page under 运维审计, so its
		// list/revoke APIs carry their own buttons; issuing an invitation
		// (create + candidates) stays on 成员管理 (system_member).
		{Method: http.MethodGet, Path: "/api/tenant/invites", Permission: "system:invite:query", MenuCode: "system_invite", Handler: listInvitesHandler},
		{Method: http.MethodGet, Path: "/api/tenant/invite-candidates", Permission: "system:member:invite", MenuCode: "system_member", Handler: listInviteCandidatesHandler},
		{Method: http.MethodPost, Path: "/api/tenant/invites", Permission: "system:member:invite:create", MenuCode: "system_member", AuditAction: "invite", Handler: createInviteHandler},
		// AuditModule stays system.member: invitations are still a member-domain
		// resource even though the record page lives under 运维审计.
		{Method: http.MethodDelete, Path: "/api/tenant/invites/:id", Permission: "system:invite:delete", MenuCode: "system_invite", AuditModule: "system.member", AuditAction: "delete", Handler: deleteInviteHandler},

		// Console edit of the tenant's own fields. Code and slug have their own
		// endpoints; this one is name and remark.
		{Method: http.MethodPut, Path: "/api/platform/tenants/:id", Platform: true, Permission: "platform:tenant:info", MenuCode: "platform_tenants", AuditPermission: "platform", Handler: updatePlatformTenantHandler},

		// Login-only read of system configs (date format, copyright,
		// ...). The settings page still uses /api/system/configs with
		// system:config:query; this endpoint exists so the UI config store can
		// load without that permission. Secret values are masked by the store.
		// Appended at the end so routes.golden stays append-only.
		{Method: http.MethodGet, Path: "/api/system/configs/public", Handler: listPublicConfigsHandler},
		// Login-only read of the effective upload size ceiling (MiB) from the
		// default storage config. The upload modal renders it in the dropzone
		// hint and applies the same value client-side; no permission code so
		// every signed-in uploader sees the number the server enforces.
		{Method: http.MethodGet, Path: "/api/system/upload-limit", Handler: uploadLimitHandler},

		// ---- mail ----
		// The log page has its own page/button under 运维审计.
		{Method: http.MethodGet, Path: "/api/system/mail-logs", Permission: "system:mail-log:query", MenuCode: "system_mail_log", Handler: listMailLogsHandler},

		// ---- tenant config overrides ----
		// Tenant settings page (migrations/081): the keys allowlisted by
		// sys_config.tenant_overridable, with override/reset. Appended at the
		// end so routes.golden stays append-only.
		{Method: http.MethodGet, Path: "/api/system/tenant-configs", Permission: "system:tenantConfig:query", MenuCode: "system_tenant_config", Handler: listTenantConfigsHandler},
		{Method: http.MethodPut, Path: "/api/system/tenant-configs/:key", Permission: "system:tenantConfig:update", MenuCode: "system_tenant_config", Handler: updateTenantConfigHandler},
		{Method: http.MethodDelete, Path: "/api/system/tenant-configs/:key", Permission: "system:tenantConfig:reset", MenuCode: "system_tenant_config", Handler: resetTenantConfigHandler},

		// Platform user console: tenants an account belongs to, opened from the
		// membership count column. Appended at the end so routes.golden stays
		// append-only.
		{Method: http.MethodGet, Path: "/api/system/users/:id/tenants", Platform: true, Permission: "system:user:tenants", Handler: listUserTenantsHandler},
		// ---- mail templates (migrations/100) ----
		// Code-defined templates with DB overrides; the page lives under
		// 系统管理. Appended at the end so routes.golden stays append-only.
		{Method: http.MethodGet, Path: "/api/system/mail-templates", Platform: true, Permission: "system:mail-template:query", MenuCode: "system_config_mail_template", MenuName: "查询邮件模板", Handler: listMailTemplatesHandler},
		{Method: http.MethodGet, Path: "/api/system/mail-templates/:code/content", Platform: true, Permission: "system:mail-template:content", MenuCode: "system_config_mail_template", Handler: getMailTemplateContentHandler},
		{Method: http.MethodPut, Path: "/api/system/mail-templates/:code/content", Platform: true, Permission: "system:mail-template:update", MenuCode: "system_config_mail_template", MenuName: "修改邮件模板", AuditModule: "system.mail_template", AuditAction: "update", Handler: saveMailTemplateContentHandler},
		{Method: http.MethodPut, Path: "/api/system/mail-templates/:code/enabled", Platform: true, Permission: "system:mail-template:status", MenuCode: "system_config_mail_template", AuditModule: "system.mail_template", AuditAction: "update", Handler: setMailTemplateEnabledHandler},
		{Method: http.MethodPost, Path: "/api/system/mail-templates/:code/reset", Platform: true, Permission: "system:mail-template:reset", MenuCode: "system_config_mail_template", AuditModule: "system.mail_template", AuditAction: "reset", Handler: resetMailTemplateHandler},
		{Method: http.MethodPost, Path: "/api/system/mail-templates/:code/preview", Platform: true, Permission: "system:mail-template:preview", MenuCode: "system_config_mail_template", Handler: previewMailTemplateHandler},
		{Method: http.MethodPost, Path: "/api/system/mail-templates/:code/test", Platform: true, Permission: "system:mail-template:test", RateLimit: 5, MenuCode: "system_config_mail_template", AuditModule: "system.mail_template", AuditAction: "execute", Handler: testMailTemplateHandler},
		// Plan version history (audit snapshots). Appended at the end so
		// routes.golden stays append-only; reuses platform:plan:query so no new
		// menu button is created.
		{Method: http.MethodGet, Path: "/api/platform/plans/:id/versions", Platform: true, Permission: "platform:plan:query", MenuCode: "platform_plans", Handler: listPlatformPlanVersionsHandler},

		// ---- picker options (cross-page reads) ----
		// Pages render pickers fed by another page's list endpoint (members
		// picks roles/departments/positions, roles picks departments,
		// departments picks leader candidates from members). Those callers
		// hold the owning page's buttons, not the target page's query button,
		// so each option endpoint accepts every button whose screen reads it.
		// Appended after every code above has been declared: menuperm keys a
		// button's method/path on its first declaration, so these shared reads
		// never move an existing button onto a picker route.
		{Method: http.MethodGet, Path: "/api/system/options/departments", AnyOf: []string{"system:department:query", "system:role:query", "system:role:update", "system:role:grant", "system:role:grants", "system:member:query", "system:member:invite", "system:member:update"}, Handler: listDepartmentsHandler},
		{Method: http.MethodGet, Path: "/api/system/options/positions", AnyOf: []string{"system:position:query", "system:member:query", "system:member:invite", "system:member:update"}, Handler: listPositionsHandler},
		{Method: http.MethodGet, Path: "/api/system/options/roles", AnyOf: []string{"system:role:query", "system:member:query", "system:member:invite", "system:member:update"}, Handler: listRolesHandler},
		{Method: http.MethodGet, Path: "/api/tenant/options/members", AnyOf: []string{"system:member:query", "system:department:query", "system:department:create", "system:department:update"}, Handler: listMembersHandler},

		// Login-only read of whether a usable default SMTP account exists.
		// Pages with mail-only actions (email-change code, invites, template
		// test) disable those controls up front; appended at the end so
		// routes.golden stays append-only.
		{Method: http.MethodGet, Path: "/api/system/mail-status", Handler: mailStatusHandler},

		// Explicitly demote the default account. Zero defaults is a valid
		// state for mail (unlike storage), so no replacement is promoted.
		// Appended so routes.golden stays append-only.
		{Method: http.MethodDelete, Path: "/api/system/mail-configs/:id/default", Platform: true, Permission: "system:config:mail:default", MenuCode: "system_config_mail", Handler: unsetDefaultMailConfigHandler},

		// SMS gateway configs (multi-provider). Appended so routes.golden
		// stays append-only, like the other config tabs.
		{Method: http.MethodGet, Path: "/api/system/sms-configs", Platform: true, Permission: "system:config:sms", MenuCode: "system_config_sms", Handler: listSmsConfigsHandler},
		{Method: http.MethodPost, Path: "/api/system/sms-configs", Platform: true, Permission: "system:config:sms:create", MenuCode: "system_config_sms", Handler: createSmsConfigHandler},
		{Method: http.MethodPut, Path: "/api/system/sms-configs/:id", Platform: true, Permission: "system:config:sms:update", MenuCode: "system_config_sms", Handler: updateSmsConfigHandler},
		{Method: http.MethodPut, Path: "/api/system/sms-configs/:id/enabled", Platform: true, Permission: "system:config:sms:status", MenuCode: "system_config_sms", Handler: updateSmsConfigStatusHandler},
		{Method: http.MethodPut, Path: "/api/system/sms-configs/:id/default", Platform: true, Permission: "system:config:sms:default", MenuCode: "system_config_sms", Handler: setDefaultSmsConfigHandler},
		{Method: http.MethodDelete, Path: "/api/system/sms-configs/:id", Platform: true, Permission: "system:config:sms:delete", MenuCode: "system_config_sms", Handler: deleteSmsConfigHandler},
		{Method: http.MethodDelete, Path: "/api/system/sms-configs/:id/default", Platform: true, Permission: "system:config:sms:default", MenuCode: "system_config_sms", Handler: unsetDefaultSmsConfigHandler},
		// SMS scene templates (code-defined catalogue, operator-editable
		// content). Appended so routes.golden stays append-only, like 邮件模板.
		{Method: http.MethodGet, Path: "/api/system/sms-templates", Platform: true, Permission: "system:sms-template:query", MenuCode: "system_config_sms_template", Handler: listSmsTemplatesHandler},
		{Method: http.MethodGet, Path: "/api/system/sms-templates/:code/content", Platform: true, Permission: "system:sms-template:content", MenuCode: "system_config_sms_template", Handler: getSmsTemplateContentHandler},
		{Method: http.MethodPut, Path: "/api/system/sms-templates/:code/content", Platform: true, Permission: "system:sms-template:update", MenuCode: "system_config_sms_template", AuditModule: "system.sms_template", AuditAction: "update", Handler: saveSmsTemplateContentHandler},
		{Method: http.MethodPut, Path: "/api/system/sms-templates/:code/enabled", Platform: true, Permission: "system:sms-template:status", MenuCode: "system_config_sms_template", AuditModule: "system.sms_template", AuditAction: "update", Handler: setSmsTemplateEnabledHandler},
		{Method: http.MethodPost, Path: "/api/system/sms-templates/:code/reset", Platform: true, Permission: "system:sms-template:reset", MenuCode: "system_config_sms_template", AuditModule: "system.sms_template", AuditAction: "reset", Handler: resetSmsTemplateHandler},
		{Method: http.MethodPost, Path: "/api/system/sms-templates/:code/preview", Platform: true, Permission: "system:sms-template:preview", MenuCode: "system_config_sms_template", Handler: previewSmsTemplateHandler},
		{Method: http.MethodPost, Path: "/api/system/sms-templates/:code/test", Platform: true, Permission: "system:sms-template:test", RateLimit: 5, MenuCode: "system_config_sms_template", AuditModule: "system.sms_template", AuditAction: "execute", Handler: testSmsTemplateHandler},

		// Login-only read of whether a usable default SMS gateway exists. The
		// profile page disables self-service mobile editing up front when no
		// gateway is promoted. Appended so routes.golden stays append-only.
		{Method: http.MethodGet, Path: "/api/system/sms-status", Handler: smsStatusHandler},

		// ---- third-party identity binding ----
		// Binding closes the loop the callback opens: an unbound external
		// identity leaves the callback with a one-time bind token, and this
		// endpoint swaps it (plus existing account credentials) for a full
		// session. GET/DELETE /identities back the personal center's
		// "社交绑定" block. Appended so routes.golden stays append-only.
		{Method: http.MethodPost, Path: "/api/auth/oauth/bind", Public: true, RateLimit: loginRateLimit, AuditModule: "auth.session", AuditAction: "login", Handler: bindOAuthHandler},
		{Method: http.MethodGet, Path: "/api/auth/identities", Handler: listMyIdentitiesHandler},
		{Method: http.MethodDelete, Path: "/api/auth/identities/:id", AuditModule: "auth.profile", AuditAction: "unbind_oauth", Handler: unbindIdentityHandler},

		// Apple posts the authorization response back as a form
		// (response_mode=form_post), so the callback accepts POST too.
		// Appended so routes.golden stays append-only.
		{Method: http.MethodPost, Path: "/api/auth/oauth/:id/callback", Public: true, RateLimit: loginRateLimit, Handler: oauthCallbackHandler},
		// Connectivity probe for one configured provider (discovery, endpoint
		// reachability, credentials shape). Reuses the update permission so no
		// new menu button is needed. Appended so routes.golden stays append-only.
		{Method: http.MethodPost, Path: "/api/system/auth-providers/:id/test", Platform: true, Permission: "system:config:auth-provider:update", AuditAction: "execute", MenuCode: "system_config_oauth", Handler: testAuthProviderHandler},
		// Every configured social sign-in entry (disabled ones included) for
		// the personal center's 社交绑定 page. Appended so routes.golden stays
		// append-only.
		{Method: http.MethodGet, Path: "/api/auth/social-providers", Handler: listSocialProvidersHandler},
	}
}

// healthHandlerAdapter adapts the zero-dependency health endpoint (it does
// not need app.Context) to the plugin.Route.Handler signature.
func healthHandlerAdapter(*app.Context) http.HandlerFunc { return healthHandler() }

// Hooks provides the middleware implementations the kernel wires into the
// two request chains. Chain order lives in kernel/router.go.
func Hooks(ctx *app.Context) plugin.Hooks {
	return plugin.Hooks{
		Localize:     localizeHook(ctx),
		HostTenant:   hostTenantHook(ctx),
		Authenticate: func(next http.HandlerFunc) http.HandlerFunc { return authenticate(ctx, next) },
		Tenant:       tenantHook(ctx),
		Audit:        func(route plugin.Route, next http.HandlerFunc) http.HandlerFunc { return auditRoute(ctx, route, next) },
		Guard:        func(route plugin.Route, next http.HandlerFunc) http.HandlerFunc { return guard(ctx, route, next) },
		RateLimit:    rateLimitHook(ctx),
		Gate:         func(pluginID string, next http.HandlerFunc) http.HandlerFunc { return pluginGate(ctx, pluginID, next) },
	}
}

func boolPtr(value bool) *bool { return &value }

// guard nests wrappers so the last wrap runs first: platform, then permission.
func guard(ctx *app.Context, route plugin.Route, next http.HandlerFunc) http.HandlerFunc {
	switch {
	case len(route.AnyOf) > 0:
		next = requireAnyPermission(ctx, route.AnyOf, next)
	case route.Permission != "":
		next = requirePermission(ctx, route.Permission, next)
	}
	if route.Platform {
		next = requirePlatform(ctx, next)
	}
	// Outermost: block everything except the few routes the forced-change
	// dialog needs before any permission or feature check runs.
	return requirePasswordChanged(next)
}

// requirePasswordChanged keeps a first-login session inside the change-password
// flow. The flag comes from the user row on every authenticated request, so it
// clears immediately after ChangeSelfPassword without reissuing the token.
func requirePasswordChanged(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		required, ok := ctxkey.MustChangePasswordFrom(r.Context())
		if ok && required && !passwordChangeExempt(r.Method, r.URL.Path) {
			fail(w, r, http.StatusForbidden, apierrors.CodePasswordChangeRequired, "errors.password_change_required")
			return
		}
		next(w, r)
	}
}

// passwordChangeExempt covers the profile bootstrap (profile + codes + menus
// are fetched together by the client) and the change itself. Logout is public,
// so it never reaches this middleware.
func passwordChangeExempt(method, path string) bool {
	switch {
	case path == "/api/auth/change-password" && method == http.MethodPost:
	case path == "/api/auth/profile" && method == http.MethodGet:
	case path == "/api/auth/codes" && method == http.MethodGet:
	case path == "/api/auth/menus" && method == http.MethodGet:
	default:
		return false
	}
	return true
}
