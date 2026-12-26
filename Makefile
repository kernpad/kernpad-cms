VERSION ?= 1.0.0
IMAGE ?= kernpad:$(VERSION)
PLATFORMS ?= linux/amd64,linux/arm64
GO ?= go
NODE ?= node
PNPM ?= pnpm

.PHONY: test test-go admin build build-linux build-arm64 docker-build docker-buildx docker-up docker-full docker-down

test: test-go admin

test-go:
	$(GO) test ./...

admin:
	cd web/admin && $(PNPM) build

build: admin
	$(GO) build -trimpath -ldflags "-s -w -X kernpad.Version=$(VERSION)" -o kernpad.exe ./cmd/kernpad

build-linux: admin
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -trimpath -ldflags "-s -w -X kernpad.Version=$(VERSION)" -o dist/kernpad-linux-amd64 ./cmd/kernpad

build-arm64: admin
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build -trimpath -ldflags "-s -w -X kernpad.Version=$(VERSION)" -o dist/kernpad-linux-arm64 ./cmd/kernpad

docker-build:
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE) .

docker-buildx:
	docker buildx build --platform $(PLATFORMS) --build-arg VERSION=$(VERSION) -t $(IMAGE) --push .

docker-up:
	KERNPAD_VERSION=$(VERSION) docker compose up -d --build

docker-full:
	KERNPAD_VERSION=$(VERSION) KERNPAD_REDIS_ADDR=redis:6379 KERNPAD_MEILI_HOST=http://meilisearch:7700 docker compose --profile cache --profile search up -d --build

docker-down:
	docker compose down
