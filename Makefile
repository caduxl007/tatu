.PHONY: build test vet fmt install clean test-install

BIN := bin/tatu
# Default sem sudo (mesma filosofia do install.sh). Para /usr/local/bin:
#   sudo make install PREFIX=/usr/local/bin
PREFIX ?= $(HOME)/.local/bin

build:
	go build -ldflags "-X main.Version=$$(git describe --tags 2>/dev/null || echo dev)" -o $(BIN) ./cmd/tatu

test:
	go test -race ./...

test-install: ## instalador de ponta a ponta contra release local (file://)
	scripts/test-install.sh

vet:
	go vet ./...

fmt:
	gofmt -w .

install: build
	@mkdir -p $(PREFIX)
	install -m 0755 $(BIN) $(PREFIX)/tatu
	@echo "→ instalado: $(PREFIX)/tatu"
	@case ":$$PATH:" in *":$(PREFIX):"*) ;; \
	  *) echo "⚠  $(PREFIX) não está no PATH. Adicione ao ~/.zshrc:"; \
	     echo "      export PATH=\"$$HOME/.local/bin:$$PATH\"" ;; esac

app: ## monta app/TatuBar/app/TatuBar.app
	./app/build-app.sh

clean:
	rm -rf bin app/TatuBar/.build app/TatuBar/app
