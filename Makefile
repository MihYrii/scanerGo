APP := bin/eanscanner

.PHONY: build run test test-pure test-race test-integration test-load fmt vet clean

build:
	mkdir -p bin
	CGO_ENABLED=1 go build -trimpath -o $(APP) ./cmd/eanscanner

run:
	CGO_ENABLED=1 go run ./cmd/eanscanner

test:
	go test ./internal/...

test-pure:
	go test ./internal/barcode ./internal/protocol ./internal/storage ./internal/logger ./internal/profiles ./internal/importer ./internal/gui/i18n

test-race:
	go test -race ./internal/...

test-integration:
	go test -tags=integration -race ./tests/integration/...

test-load:
	go test -tags=load ./tests/system/...

fmt:
	gofmt -w .

vet:
	go vet ./...

clean:
	rm -rf bin
