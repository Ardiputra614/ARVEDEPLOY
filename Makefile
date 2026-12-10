.PHONY: build test fmt vet lint package clean

APP_VERSION ?= 0.1.0
BUILD_DIR := bin

build:
	@mkdir -p $(BUILD_DIR)
	cd backend && go build -trimpath -ldflags="-s -w -X main.version=$(APP_VERSION)" -o ../$(BUILD_DIR)/arvedeploy-api ./cmd/arvedeploy-api
	cd backend && go build -trimpath -ldflags="-s -w -X main.version=$(APP_VERSION)" -o ../$(BUILD_DIR)/arvedeploy-worker ./cmd/arvedeploy-worker

test:
	cd backend && go test -race -v ./...

fmt:
	cd backend && gofmt -w .

vet:
	cd backend && go vet ./...

lint: vet
	@command -v shellcheck >/dev/null 2>&1 && shellcheck scripts/*.sh || echo "shellcheck not installed, running bash -n"
	@for f in scripts/*.sh; do bash -n "$$f"; done

dashboard-build:
	cd dashboard && npm ci && npm run build

clean:
	rm -rf $(BUILD_DIR) dashboard/dist
