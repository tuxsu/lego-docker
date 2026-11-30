VERSION ?= dev
COMMIT ?= $(shell git rev-parse HEAD)
BUILD_DATE ?= $(shell git show -s --format=%cI HEAD)
IMAGE ?= lego-manager:local
PLATFORMS ?= linux/amd64,linux/arm64,linux/arm/v7
LDFLAGS = -s -w -X lego-manager/internal/version.Version=$(VERSION) -X lego-manager/internal/version.Commit=$(COMMIT) -X lego-manager/internal/version.BuildDate=$(BUILD_DATE) -X lego-manager/internal/version.LegoVersion=5.8.2

.PHONY: build test image image-multi image-acceptance
build:
	CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="$(LDFLAGS)" -o dist/lego-manager ./cmd/manager

test:
	go test ./...

image:
	docker build --build-arg VERSION="$(VERSION)" --build-arg COMMIT="$(COMMIT)" --build-arg BUILD_DATE="$(BUILD_DATE)" -t "$(IMAGE)" .

image-multi:
	mkdir -p build-output
	docker buildx build --platform "$(PLATFORMS)" --build-arg VERSION="$(VERSION)" --build-arg COMMIT="$(COMMIT)" --build-arg BUILD_DATE="$(BUILD_DATE)" --output type=oci,dest=build-output/lego-manager.tar .

image-acceptance:
	sh tests/image/linux-acceptance.sh "$(IMAGE)"
