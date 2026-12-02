.PHONY: build test vet install clean

VERSION ?= 1.0.0-rc.1
GOCACHE ?= $(CURDIR)/.cache/go-build

build:
	mkdir -p bin
	GOCACHE=$(GOCACHE) go build -ldflags "-X github.com/Hiverwin/codex-remote/internal/cli.Version=$(VERSION)" -o bin/codex-remote ./cmd/codex-remote

test:
	GOCACHE=$(GOCACHE) go test ./...
	sh -n scripts/install.sh

vet:
	GOCACHE=$(GOCACHE) go vet ./...

install: build
	mkdir -p "$(HOME)/.local/bin"
	cp bin/codex-remote "$(HOME)/.local/bin/codex-remote"
	@echo "Installed to $(HOME)/.local/bin/codex-remote"

clean:
	rm -rf bin .cache
