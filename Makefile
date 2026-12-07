# NobreAI Cockpit: build, instalação e configuração.
# `make` (ou `make help`) lista os alvos.

PREFIX     ?= $(HOME)/.local
BINDIR     ?= $(PREFIX)/bin
NOBRE_ADDR ?= 127.0.0.1:7420
DEMO_ADDR  ?= 127.0.0.1:7421
DEV_ADDR   ?= 127.0.0.1:7422

# Versão gravada nos binários (git describe; "dev" fora de um repositório).
VERSION    ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
GO_LDFLAGS  = -X github.com/nobretech/nobreai-cockpit/internal/version.Version=$(VERSION)

# Serviço do nobred: launchd no macOS (o `nobre setup` grava o LaunchAgent
# com este rótulo), systemd do usuário nos demais.
UNAME         := $(shell uname -s)
LAUNCHD_LABEL := io.nobretech.nobred
ifeq ($(UNAME),Darwin)
LAUNCHD_TARGET = gui/$$(id -u)/$(LAUNCHD_LABEL)
SVC_TOOL       = launchctl
SVC_INSTALLED  = launchctl print $(LAUNCHD_TARGET) >/dev/null 2>&1
SVC_ACTIVE     = launchctl print $(LAUNCHD_TARGET) 2>/dev/null | grep -q 'state = running'
SVC_STATE      = if $(SVC_ACTIVE); then echo active; elif $(SVC_INSTALLED); then echo inactive; else echo "não instalado"; fi
SVC_RESTART    = launchctl kickstart -k $(LAUNCHD_TARGET)
SVC_SHOW       = launchctl print $(LAUNCHD_TARGET) 2>/dev/null | grep -E '^[[:space:]]*(state|pid|path) = '
SVC_LOGS       = tail -F $(HOME)/Library/Logs/nobred.log
else
SVC_TOOL       = systemctl
SVC_ACTIVE     = systemctl --user is-active --quiet nobred
SVC_INSTALLED  = systemctl --user cat nobred >/dev/null 2>&1
SVC_STATE      = systemctl --user is-active nobred || true
SVC_RESTART    = systemctl --user restart nobred
SVC_SHOW       = systemctl --user show nobred --property=MainPID,ActiveEnterTimestamp,FragmentPath 2>/dev/null
SVC_LOGS       = journalctl --user -u nobred -f
endif

.DEFAULT_GOAL := help
.PHONY: help check web build build-team install setup setup-dry-run update restart status logs demo dev dev-web dev-demo test test-install test-release-notes dist clean uninstall uninstall-dry-run

help: ## mostra esta ajuda
	@echo "NobreAI Cockpit"
	@echo
	@echo "Primeira instalação:  make check && make setup"
	@echo "Atualizar:            git pull && make update"
	@echo
	@grep -E '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "}; {printf "  %-18s %s\n", $$1, $$2}'
	@echo
	@echo "Variáveis: PREFIX=$(PREFIX)  BINDIR=$(BINDIR)  NOBRE_ADDR=$(NOBRE_ADDR)"

check: ## confere as dependências (go, node, pnpm, systemd ou launchd, claude, kiro-cli ou agy, PATH)
	@ok=1; \
	for t in go node pnpm git curl $(SVC_TOOL); do \
	  if command -v $$t >/dev/null 2>&1; then printf '✓ %-10s %s\n' $$t "$$(command -v $$t)"; \
	  else printf '! %-10s não encontrado\n' $$t; ok=0; fi; \
	done; \
	want=$$(sed -n 's/^go //p' go.mod); \
	have=$$(go env GOVERSION 2>/dev/null | sed 's/^go//'); \
	if [ -n "$$have" ] && [ "$$(printf '%s\n%s\n' "$$want" "$$have" | sort -V | head -1)" != "$$want" ]; then \
	  echo "! go $$have é mais antigo que o exigido pelo go.mod ($$want)"; ok=0; \
	elif [ -n "$$have" ]; then echo "✓ go $$have (go.mod pede $$want)"; fi; \
	if [ "$(UNAME)" = Darwin ]; then echo "✓ launchd (macOS): o nobred roda como LaunchAgent"; \
	elif systemctl --user show-environment >/dev/null 2>&1; then echo "✓ systemd do usuário disponível"; \
	elif [ -n "$$WSL_DISTRO_NAME" ] || [ -n "$$WSL_INTEROP" ] || grep -qi microsoft /proc/version 2>/dev/null; then \
	  echo "! systemctl --user não responde no WSL2 (adicione [boot] systemd=true em /etc/wsl.conf e rode 'wsl --shutdown' no PowerShell)"; ok=0; \
	else echo "! systemctl --user não responde (o nobred roda como serviço de usuário do systemd)"; ok=0; fi; \
	ag=; for a in claude kiro-cli agy; do \
	  p=$$(command -v $$a 2>/dev/null); \
	  if [ -z "$$p" ] && [ -x "$$HOME/.local/bin/$$a" ]; then p="$$HOME/.local/bin/$$a"; fi; \
	  if [ -n "$$p" ]; then ag="$$ag $$p"; fi; \
	done; \
	if [ -n "$$ag" ]; then printf '✓ %-10s%s\n' agente "$$ag"; \
	else echo "! nenhum agente encontrado (instale o Claude Code, o kiro-cli ou o agy)"; ok=0; fi; \
	case ":$$PATH:" in *":$(BINDIR):"*) echo "✓ $(BINDIR) está no PATH";; \
	  *) echo "! $(BINDIR) não está no PATH (adicione ao seu ~/.zshrc ou ~/.bashrc)"; ok=0;; esac; \
	if [ $$ok = 1 ]; then echo; echo "Tudo certo. Próximo passo: make setup"; \
	else echo; echo "Resolva os itens com ! antes de seguir."; exit 1; fi

web: ## compila a interface web (web/dist, embutida no nobred)
	pnpm -C web install && pnpm -C web build

build: web build-team ## compila ./nobre, ./nobred e ./nobre-team (com a interface embutida)
	go build -ldflags "$(GO_LDFLAGS)" -o nobre ./cmd/nobre
	go build -ldflags "$(GO_LDFLAGS)" -o nobred ./cmd/nobred

build-team: web ## compila só o servidor do time (./nobre-team)
	go build -ldflags "$(GO_LDFLAGS)" -o nobre-team ./cmd/nobre-team

install: build ## instala nobre, nobred e nobre-team em BINDIR (não reinicia o daemon)
	install -d "$(BINDIR)"
	install -m755 nobre nobred nobre-team "$(BINDIR)/"
	@echo "Instalado em $(BINDIR)."
	@if [ "$(filter update,$(MAKECMDGOALS))" = "" ] && $(SVC_ACTIVE); then \
	  echo "O nobred está rodando com a versão anterior. Rode 'make restart' para trocar."; fi

setup: install ## instala e configura: hooks, skill e status line do Claude Code e o serviço nobred
	"$(BINDIR)/nobre" setup $(SETUP_ARGS)

setup-dry-run: install ## mostra o que o setup mudaria, sem gravar nada
	"$(BINDIR)/nobre" setup --dry-run $(SETUP_ARGS)

update: install ## reinstala os binários e reinicia o daemon (reabre os terminais abertos)
	@$(MAKE) --no-print-directory restart

restart: ## reinicia o nobred e reabre os terminais abertos
	@$(SVC_INSTALLED) || { echo "! o serviço do nobred não está instalado: rode make setup"; exit 1; }
	$(SVC_RESTART)
	@for i in 1 2 3 4 5 6 7 8 9 10; do curl -fsS -o /dev/null "http://$(NOBRE_ADDR)/api/health" 2>/dev/null && break; sleep 0.5; done
	@$(MAKE) --no-print-directory status

status: ## mostra o serviço e se a API responde
	@printf 'Serviço nobred: '; $(SVC_STATE)
	@$(SVC_SHOW) | sed 's/^[[:space:]]*/  /' || true
	@if curl -fsS "http://$(NOBRE_ADDR)/api/health" 2>/dev/null; then \
	  echo; echo "Interface: http://$(NOBRE_ADDR)"; \
	else echo "! a API não respondeu em http://$(NOBRE_ADDR)"; fi

uninstall: ## desfaz o setup (hooks, status line, skill, serviço) e apaga os binários; o banco fica
	@test -x "$(BINDIR)/nobre" || { echo "! $(BINDIR)/nobre não encontrado"; exit 1; }
	"$(BINDIR)/nobre" setup --remover
	rm -f "$(BINDIR)/nobre" "$(BINDIR)/nobred" "$(BINDIR)/nobre-team"
	@echo "Binários apagados de $(BINDIR)."

uninstall-dry-run: ## mostra o que o make uninstall removeria
	@test -x "$(BINDIR)/nobre" || { echo "! $(BINDIR)/nobre não encontrado"; exit 1; }
	"$(BINDIR)/nobre" setup --remover --dry-run
	@echo "[dry-run] Apagaria $(BINDIR)/nobre, $(BINDIR)/nobred e $(BINDIR)/nobre-team"

logs: ## acompanha o log do nobred
	$(SVC_LOGS)

demo: build ## sobe um nobred com dados de demonstração em DEMO_ADDR (banco separado)
	@echo "Demonstração em http://$(DEMO_ADDR) (Ctrl+C para sair)"
	NOBRE_ADDR=$(DEMO_ADDR) ./nobred --seed-demo

# Desenvolvimento: HMR instantâneo na interface (http://127.0.0.1:5173) sem `make update`.
dev: ## sobe nobred em DEV_ADDR (com auto-reload Go) + Vite HMR em :5173
	DEV_ADDR=$(DEV_ADDR) bash scripts/dev.sh

dev-web: ## sobe só o Vite HMR em :5173 apontando para o nobred já ativo em :7420
	pnpm -C web dev

dev-demo: ## igual a make dev, mas com banco de demonstração isolado (--seed-demo)
	DEV_ADDR=$(DEV_ADDR) bash scripts/dev.sh --seed-demo

test: ## roda go vet, testes Go, testes da interface, do install.sh e das notas de versão
	go vet ./... && go test ./... && pnpm -C web test --run
	@$(MAKE) --no-print-directory test-install
	@$(MAKE) --no-print-directory test-release-notes

test-install: ## testa o install.sh com binários falsos
	bash scripts/test-install.sh

test-release-notes: ## testa a extração das notas de versão do CHANGELOG.md
	bash scripts/test-release-notes.sh

# Pacotes da release: tar.gz (macOS e Linux), zip (Windows) e checksums.txt.
DIST_TARGETS = darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64 windows/arm64

dist: web ## empacota nobre, nobred e nobre-team para macOS, Linux e Windows em dist/ (VERSION=v0.1.0)
	rm -rf dist
	mkdir -p dist/work
	@set -e; for t in $(DIST_TARGETS); do \
	  os=$${t%/*}; arch=$${t#*/}; w=dist/work/$${os}_$${arch}; \
	  mkdir -p $$w; \
	  if [ "$$os" = windows ]; then \
	    pkg=nobreai-cockpit_$(VERSION)_$${os}_$${arch}.zip; \
	    echo "==> $$pkg"; \
	    for c in nobre nobred nobre-team; do \
	      CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "-s -w $(GO_LDFLAGS)" -o $$w/$$c.exe ./cmd/$$c; \
	    done; \
	    if command -v zip >/dev/null 2>&1; then \
	      (cd $$w && zip -q -r ../../$$pkg nobre.exe nobred.exe nobre-team.exe); \
	    else \
	      python3 -c 'import sys,zipfile; z=zipfile.ZipFile(sys.argv[1],"w",zipfile.ZIP_DEFLATED); [z.write(sys.argv[2]+"/"+f, f) for f in ("nobre.exe","nobred.exe","nobre-team.exe")]; z.close()' dist/$$pkg $$w; \
	    fi; \
	  else \
	    pkg=nobreai-cockpit_$(VERSION)_$${os}_$${arch}.tar.gz; \
	    echo "==> $$pkg"; \
	    for c in nobre nobred nobre-team; do \
	      CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "-s -w $(GO_LDFLAGS)" -o $$w/$$c ./cmd/$$c; \
	    done; \
	    tar -C $$w -czf dist/$$pkg nobre nobred nobre-team; \
	  fi; \
	done
	rm -rf dist/work
	@cd dist && if command -v sha256sum >/dev/null 2>&1; then sha256sum *.tar.gz *.zip; else shasum -a 256 *.tar.gz *.zip; fi > checksums.txt
	@echo "Pacotes e checksums.txt em dist/."

clean: ## apaga os binários, os pacotes e o build da interface
	rm -rf dist
	rm -f nobre nobred nobre-team
	find web/dist -mindepth 1 ! -name .gitkeep -exec rm -rf {} +
