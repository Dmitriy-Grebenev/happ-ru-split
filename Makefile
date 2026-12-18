BIN := happ-ru-split
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all build test vet fmt clean update-cidrs install

all: build

build:
	go build -trimpath -ldflags '$(LDFLAGS)' -o bin/$(BIN) ./cmd/$(BIN)

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

# Refresh the bundled CIDR list from ipverse/rir-ip (same source as amnezia-ru-split).
update-cidrs:
	./tools/update-ru-cidrs.sh

# Local install (system + systemd unit). Also installs the list and helper tools.
install: build
	sudo ./install.sh

clean:
	rm -rf bin dist
