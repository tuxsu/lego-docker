.DEFAULT_GOAL := build

VERSION ?= v1.0.1
COMMIT ?= $(shell git rev-parse HEAD)
BUILD_DATE ?= $(shell git show -s --format=%cI HEAD)
IMAGE ?= lego-manager:local
PLATFORMS ?= linux/amd64,linux/arm64,linux/arm/v7
OUTPUT ?= dist/lego-manager
TEST_TIMEOUT ?= 600s
ACTIONLINT ?= go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.11
LEGO_VERSION := $(shell sed -n 's|^ARG LEGO_IMAGE=goacme/lego:v\([^@]*\)@.*|\1|p' Dockerfile)
LDFLAGS = -s -w -X github.com/tuxsu/lego-docker/internal/version.Version=$(VERSION) -X github.com/tuxsu/lego-docker/internal/version.Commit=$(COMMIT) -X github.com/tuxsu/lego-docker/internal/version.BuildDate=$(BUILD_DATE) -X github.com/tuxsu/lego-docker/internal/version.LegoVersion=$(LEGO_VERSION)

.PHONY: check format-check vet test race build cross-build workflow-check image image-multi image-acceptance image-acceptance-multi
check: format-check vet test race build cross-build

format-check:
	@unformatted="$$(gofmt -l .)" || exit 1; test -z "$$unformatted" || { printf 'Run gofmt on:\n%s\n' "$$unformatted"; exit 1; }

vet:
	go vet ./...

build:
	CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="$(LDFLAGS)" -o "$(OUTPUT)" ./cmd/manager

test:
	go test -timeout="$(TEST_TIMEOUT)" ./...

race:
	go test -race -timeout="$(TEST_TIMEOUT)" ./...

cross-build:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(MAKE) build OUTPUT=dist/linux-amd64/lego-manager
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(MAKE) build OUTPUT=dist/linux-arm64/lego-manager
	CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 $(MAKE) build OUTPUT=dist/linux-arm-v7/lego-manager

workflow-check:
	$(ACTIONLINT) -shellcheck= .github/workflows/*.yml

image:
	docker build --build-arg VERSION="$(VERSION)" --build-arg COMMIT="$(COMMIT)" --build-arg BUILD_DATE="$(BUILD_DATE)" -t "$(IMAGE)" .

image-multi:
	mkdir -p build-output
	docker buildx build --platform "$(PLATFORMS)" --build-arg VERSION="$(VERSION)" --build-arg COMMIT="$(COMMIT)" --build-arg BUILD_DATE="$(BUILD_DATE)" --output type=oci,dest=build-output/lego-manager.tar .

image-acceptance:
	sh tests/image/linux-acceptance.sh "$(IMAGE)"

image-acceptance-multi:
	sh tests/image/linux-multiarch.sh "$(IMAGE)"
