# DSMS Server Makefile
# 构建于银河麒麟 V10 SP3 / C86 架构

APP_NAME    := dsms-server
CMD_DIR     := cmd/server
BUILD_DIR   := build
CONFIG_DIR  := configs
DEPLOY_DIR  := deployments

# Go 编译参数
CGO_ENABLED ?= 1          # driver-go 需要 CGO
GOOS        ?= linux
GOARCH      ?= arm64
LDFLAGS     := -s -w -X main.version=$(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")

.PHONY: all build run clean test lint deploy sql install upgrade uninstall gen-cert

all: build

## build: 编译 Go 后端二进制
build:
	@echo "Building $(APP_NAME) for $(GOOS)/$(GOARCH)..."
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=$(CGO_ENABLED) GOOS=$(GOOS) GOARCH=$(GOARCH) \
		go build -ldflags "$(LDFLAGS)" -o $(BUILD_DIR)/$(APP_NAME) ./$(CMD_DIR)
	@echo "Build complete: $(BUILD_DIR)/$(APP_NAME)"

## build-local: 本机编译（不指定 OS/ARCH，用于开发环境）
build-local:
	@echo "Building $(APP_NAME) locally..."
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=$(CGO_ENABLED) go build -ldflags "$(LDFLAGS)" -o $(BUILD_DIR)/$(APP_NAME) ./$(CMD_DIR)
	@echo "Build complete: $(BUILD_DIR)/$(APP_NAME)"

## run: 开发模式运行
run:
	go run ./$(CMD_DIR) -config $(CONFIG_DIR)/config.yaml

## test: 运行测试
test:
	go test ./internal/... -v -count=1

## lint: 代码检查
lint:
	golangci-lint run ./...

## clean: 清理构建产物
clean:
	rm -rf $(BUILD_DIR)

## sql: 初始化数据库（需要手动执行）
sql-init:
	@echo "=== MariaDB ==="
	mysql -u root -p < $(DEPLOY_DIR)/sql/mariadb_schema.sql
	mysql -u root -p dsms < $(DEPLOY_DIR)/sql/seed.sql
	@echo "=== TDengine ==="
	taos -f $(DEPLOY_DIR)/sql/tdengine_schema.sql
	@echo "Database initialization complete."

## deploy: 部署到 /opt/dsms（需 root）
deploy: build
	@echo "Deploying to /opt/dsms..."
	mkdir -p /opt/dsms /data/dsms/packages /data/dsms/web /var/log/dsms
	cp $(BUILD_DIR)/$(APP_NAME) /opt/dsms/
	cp -r $(CONFIG_DIR)/* /opt/dsms/configs/
	cp $(DEPLOY_DIR)/systemd/dsms-server.service /etc/systemd/system/
	systemctl daemon-reload
	systemctl enable dsms-server
	@echo "Deploy complete. Run: systemctl start dsms-server"

## install: 一键安装（调用 deploy/scripts/install.sh，需 root）
install:
	@bash $(DEPLOY_DIR)/scripts/install.sh

## upgrade: 一键升级（调用 deploy/scripts/upgrade.sh，需 root）
upgrade:
	@bash $(DEPLOY_DIR)/scripts/upgrade.sh

## uninstall: 卸载（调用 deploy/scripts/uninstall.sh，需 root）
uninstall:
	@bash $(DEPLOY_DIR)/scripts/uninstall.sh

## gen-cert: 生成自签 TLS 证书
gen-cert:
	@bash $(DEPLOY_DIR)/scripts/gen-cert.sh

## dev-deps: 安装开发依赖（go modules + golangci-lint）
dev-deps:
	go mod download
	go mod tidy
	go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest

## frontend: 构建前端
frontend:
	cd web && npm install && npm run build

## all-with-frontend: 全量构建（后端 + 前端）
all-with-frontend: build frontend
	@echo "Full build complete."

## help: 显示帮助
help:
	@echo "Available targets:"
	@sed -n 's/^## //p' $(MAKEFILE_LIST) | column -t -s ':'
