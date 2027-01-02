# Project metadata
NAME     := nocloud-init
VERSION  := $(shell git describe --tags --abbrev=0 2>/dev/null || echo "dev")
BUILT_BY ?= DemiCloud
BINDIR   ?= $(PREFIX)/sbin

PLATFORMS     := linux/amd64 linux/arm64
CHECK_OS      := linux
TARGZ         := 1
ASSET_VERSION := _$(VERSION)

# Release linker flags (strip + full metadata)
RELEASE_LDFLAGS := -s -w -X main.version=$(VERSION) \
	-X main.commit=$(shell git rev-parse --short HEAD) \
	-X main.date=$(shell date -u +"%Y-%m-%dT%H:%M:%SZ") \
	-X main.builtBy=$(BUILT_BY)

.DEFAULT_GOAL := build

# Shared targets from the DemiBase version pinned in go.mod
DEMIBASE     := github.com/DemiCloud/DemiBase
DEMIBASE_DIR := $(shell go mod download $(DEMIBASE) && go list -m -f '{{.Dir}}' $(DEMIBASE))
include $(DEMIBASE_DIR)/mk/release.mk
include $(DEMIBASE_DIR)/mk/go.mk
include $(DEMIBASE_DIR)/mk/ci.mk

# Install the stripped release build, not the development one
install: LDFLAGS := $(RELEASE_LDFLAGS)
install: export GOFLAGS := -trimpath
