.PHONY: build test vet fmt install clean

BIN := bin/tatu
PREFIX ?= /usr/local/bin

build:
	go build -ldflags "-X main.Version=$$(git describe --tags 2>/dev/null || echo dev)" -o $(BIN) ./cmd/tatu

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

install: build
	install -m 0755 $(BIN) $(PREFIX)/tatu

app: ## monta app/TatuBar/app/TatuBar.app
	./app/build-app.sh

clean:
	rm -rf bin app/TatuBar/.build app/TatuBar/app
