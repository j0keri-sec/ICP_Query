# Layout matches projectdiscovery/nuclei: cmd / internal / pkg.
BINARY := bin/ymicp

.PHONY: build test vet fmt

build:
	go build -o $(BINARY) ./cmd/ymicp

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w cmd internal pkg
