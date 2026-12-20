VERSION ?= $(shell git rev-parse --short=12 HEAD 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.buildVersion=$(VERSION)

.PHONY: web build build-pi test run

web:
	cd web && npm run build

build: web
	go build -ldflags "$(LDFLAGS)" -o bin/knattleikr ./cmd/knattleikr

build-pi: web
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/knattleikr-linux-arm64 ./cmd/knattleikr
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -ldflags "-s -w" -o bin/knattleikr-powerd-linux-arm64 ./cmd/knattleikr-powerd

test:
	go test -race ./...

run: build
	./bin/knattleikr
