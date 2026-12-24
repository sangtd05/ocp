VERSION ?= dev

.PHONY: build test vet fmt image up down web

build:
	mkdir -p dist
	go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o dist/ocp ./cmd/ocp

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

image:
	OCP_VERSION=$(VERSION) podman compose -f compose.yml build

up: image
	OCP_VERSION=$(VERSION) podman compose -f compose.yml up -d --force-recreate

down:
	podman compose -f compose.yml down

web:
	cd web && pnpm install --frozen-lockfile && pnpm build
