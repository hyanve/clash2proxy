.PHONY: build build-web build-go test clean

build: build-web build-go

build-web:
	cd web && npm run build

build-go:
	CGO_ENABLED=0 go build -ldflags="-s -w" -o bin/clash2proxy ./cmd/clash2proxy

test:
	go test -v ./...

clean:
	rm -rf bin/ data/
