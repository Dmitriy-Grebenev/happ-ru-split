BIN := happ-ru-split
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null | sed 's/^v//' || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
# Gio can use Vulkan on Wayland when its headers are present; the EGL/X11
# backend needs no extra development packages, so disable Vulkan by default.
TAGS ?= novulkan

.PHONY: all build test vet fmt clean update-cidrs install

all: build

build:
	go build -tags '$(TAGS)' -trimpath -ldflags '$(LDFLAGS)' -o bin/$(BIN) ./cmd/$(BIN)

test:
	go test -tags '$(TAGS)' ./...

vet:
	go vet -tags '$(TAGS)' ./...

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
