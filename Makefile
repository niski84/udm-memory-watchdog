BINARY   = udm-memory-watchdog
VERSION  = 1.0.0
LDFLAGS  = -s -w -X main.version=$(VERSION)

# UDM Pro is ARM64
GOOS     = linux
GOARCH   = arm64

.PHONY: build build-arm64 clean

build:
	go build -ldflags="$(LDFLAGS)" -o $(BINARY) ./cmd/watchdog/

build-arm64:
	CGO_ENABLED=0 GOOS=$(GOOS) GOARCH=$(GOARCH) go build -ldflags="$(LDFLAGS)" -o $(BINARY)-arm64 ./cmd/watchdog/

clean:
	rm -f $(BINARY) $(BINARY)-arm64
