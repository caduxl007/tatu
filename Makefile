.PHONY: build test vet fmt install clean test-install

BIN := bin/tatu
# Default without sudo (same philosophy as install.sh). For /usr/local/bin:
#   sudo make install PREFIX=/usr/local/bin
PREFIX ?= $(HOME)/.local/bin

build:
	go build -ldflags "-X main.Version=$$(git describe --tags 2>/dev/null || echo dev)" -o $(BIN) ./cmd/tatu

test:
	go test -race ./...

test-install: ## end-to-end installer against a local release (file://)
	scripts/test-install.sh

vet:
	go vet ./...

fmt:
	gofmt -w .

install: build
	@mkdir -p $(PREFIX)
	install -m 0755 $(BIN) $(PREFIX)/tatu
	@echo "→ installed: $(PREFIX)/tatu"
	@case ":$$PATH:" in *":$(PREFIX):"*) ;; \
	  *) echo "⚠  $(PREFIX) is not in PATH. Add it to ~/.zshrc:"; \
	     echo "      export PATH=\"$$HOME/.local/bin:$$PATH\"" ;; esac

app: ## build app/TatuBar/app/TatuBar.app
	./app/build-app.sh

clean:
	rm -rf bin app/TatuBar/.build app/TatuBar/app
