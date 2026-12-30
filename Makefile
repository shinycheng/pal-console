SHELL := /bin/sh
.PHONY: web build test race check browser image
web:
	cd web && npm ci --ignore-scripts --no-fund --no-audit && npm run build
build: web
	CGO_ENABLED=0 go build -trimpath -o bin/pal-console ./cmd/pal-console
test: web
	go test -timeout 2m ./...
race: web
	go test -timeout 3m -race ./...
check: web
	go vet ./...
	go test ./...
browser: build
	cd web && npm run test:e2e
image:
	docker build --platform linux/amd64 -t pal-console:0.4.0-rc.2 .
