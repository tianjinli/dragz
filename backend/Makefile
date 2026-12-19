.PHONY: verify build vet test test-race gen-api gen-api-check check-imports check-i18n check-migrations gofmt new-plugin verify-rls

# verify = 每阶段验收的机器可执行部分（人工冒烟见 docs/PLUGIN.md）
verify: vet build test check-imports check-i18n check-migrations gofmt gen-api-check

build:
	go build ./...

vet:
	go vet ./...

test:
	go test ./...

# -race 需要 cgo 与 C 编译器，Windows 默认没有；CI（ubuntu）与 Linux/macOS 开发机用这个。
test-race:
	CGO_ENABLED=1 go test -race ./...

# 租户隔离验收：一次性容器 + 三角色 + 全量迁移，用普通应用角色跑两条隔离测试。
# 需要 Docker；这是唯一能真正验证 RLS 谓词的入口（超级用户会绕过 RLS）。
verify-rls:
	bash ../deploy/scripts/verify-rls.sh

# 从插件注册表重新生成 openapi 文档（注册表是唯一真源）
gen-api:
	go run ./cmd/gen-api

# 生成后必须零 diff；仓库未初始化 git 时跳过 diff 检查
gen-api-check:
	go run ./cmd/gen-api
	@if git rev-parse --git-dir >/dev/null 2>&1; then \
		git diff --exit-code -- api/openapi/openapi.json \
			|| (echo "openapi.json drifted: run 'make gen-api' and commit" && exit 1) \
		&& echo "gen-api-check: ok"; \
	else \
		echo "gen-api-check: git not initialized, diff check skipped"; \
	fi

check-imports:
	bash scripts/check-imports.sh

check-i18n:
	bash scripts/check_fail_i18n.sh

check-migrations:
	bash scripts/check-migrations.sh

gofmt:
	@out=$$(gofmt -l .); \
	if [ -n "$$out" ]; then \
		echo "gofmt -l:"; \
		echo "$$out"; \
		exit 1; \
	fi

# 用法: make new-plugin ID=demo NAME=演示 FRONTEND=1 MIGRATION=1
new-plugin:
	@test -n "$(ID)" || (echo "usage: make new-plugin ID=<id> [NAME=...] [FRONTEND=1] [MIGRATION=1]" && exit 1)
	go run ./cmd/new-plugin -id "$(ID)" \
		$(if $(NAME),-name "$(NAME)",) \
		$(if $(FRONTEND),-with-frontend,) \
		$(if $(MIGRATION),-with-migration,)
