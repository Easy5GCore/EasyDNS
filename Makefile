# Release builds are tagged vX.Y.Z; match only those so other tags never name a build.
VERSION ?= $(shell git describe --tags --match 'v*' --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
LDFLAGS := -s -w -X github.com/Easy5GCore/EasyDNS/internal/version.Version=$(VERSION) -X github.com/Easy5GCore/EasyDNS/internal/version.Commit=$(COMMIT)
GOFLAGS := -trimpath
BINS    := easydns-api easydns-agent easydnsctl

# Release trust (make dist). RELEASE_SIGNING_KEY_FILE (a file) or RELEASE_SIGNING_KEY
# (the key's text, for CI) signs release.json into release.sig; neither is ever
# committed. Without one the release is unsigned: a node takes it only on the
# owner's pinned sha256. OFFLINE=1 marks the release as needing no internet
# (EasyDNS fetches nothing outside the Ubuntu archive, so there is no payload
# to add; see docs/guides/upgrade.md).
OFFLINE ?= 0
MIN_UPGRADE_FROM ?=

.PHONY: all build web go vet lint test openapi catalog clean dist release-keygen

all: build

build: web go

go:
	@mkdir -p bin
	@for b in $(BINS); do CGO_ENABLED=0 go build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o bin/$$b ./cmd/$$b || exit 1; done

# web builds the GUI into web/dist (embedded in easydns-api by web/embed.go).
web:
	@if [ -f web/package.json ]; then cd web && npm ci && npm run build; \
	else echo "web/package.json is missing: web build skipped (easydns-api embeds web/dist as it is)"; fi

vet:
	go vet ./...

lint: vet
	@command -v staticcheck >/dev/null && staticcheck ./... || echo "staticcheck not installed; skipped"

test:
	go test ./...
	scripts/test-install-answers.sh

# openapi regenerates the API spec and the web client's types from the
# handlers (run after any API change).
openapi:
	go run ./cmd/easydns-api -openapi > api/openapi.json
	@if [ -f web/package.json ]; then cd web && npm run gen:api; \
	else echo "web/package.json is missing: web client types not generated"; fi

# catalog regenerates the settings catalogs (internal/catalog/data) from the
# pinned upstream sources (BIND, chrony, Prometheus, Grafana, the exporters).
# Downloads are cached in CATALOG_CACHE.
CATALOG_CACHE ?= $(HOME)/.cache/easydns-catalog-gen
catalog:
	go run ./cmd/catalog-gen -cache $(CATALOG_CACHE)
	go test ./internal/catalog

# dist builds the release tarball: extract it on the target and run
# sudo ./install.sh.
DIST := dist/easydns-$(VERSION)-linux-amd64
dist: build
	rm -rf $(DIST) $(DIST).tar.gz
	mkdir -p $(DIST)/bin $(DIST)/packaging/frr $(DIST)/packaging/coredump
	cp $(addprefix bin/,$(BINS)) $(DIST)/bin/
	cp -r packaging/systemd packaging/etc packaging/sql $(DIST)/packaging/
	install -m 0755 packaging/frr/install-frr.sh $(DIST)/packaging/frr/
	install -D -m 0755 packaging/bind/install-bind.sh $(DIST)/packaging/bind/install-bind.sh
	install -m 0755 packaging/coredump/setup-coredump.sh $(DIST)/packaging/coredump/
	install -m 0755 packaging/answers.sh $(DIST)/packaging/answers.sh
	cp -r packaging/observability $(DIST)/packaging/
	mkdir -p $(DIST)/packaging/observability/dashboards
	cp internal/observability/dashboards/*.json $(DIST)/packaging/observability/dashboards/
	install -m 0755 packaging/install.sh $(DIST)/install.sh
	echo $(VERSION) > $(DIST)/VERSION
	go run ./cmd/releasetool manifest -dir $(DIST) -product easydns -version $(VERSION) -commit $(COMMIT) \
	  $(if $(filter 1,$(OFFLINE)),-offline) -migrations migrations $(if $(MIN_UPGRADE_FROM),-min-upgrade-from $(MIN_UPGRADE_FROM)) \
	  -requires ubuntu=26.04
	@if [ -n "$$RELEASE_SIGNING_KEY_FILE$$RELEASE_SIGNING_KEY" ]; then \
		go run ./cmd/releasetool sign -in $(DIST)/release.json -out $(DIST)/release.sig; \
	else echo "no RELEASE_SIGNING_KEY_FILE or RELEASE_SIGNING_KEY: the release is unsigned (a node takes it only on the owner's pinned sha256)"; fi
	tar -C dist -czf $(DIST).tar.gz $(notdir $(DIST))
	rm -rf $(DIST)
	@echo $(DIST).tar.gz "($$(du -h $(DIST).tar.gz | cut -f1))"

# release-keygen makes the release key pair: the private key stays with the
# release engineer (a CI secret), the public key goes to every node's
# /etc/easydns/release-keys.d/ (docs/guides/upgrade.md).
release-keygen:
	go run ./cmd/releasetool keygen -private release-key.pem -public release-key.pub

clean:
	rm -rf bin dist
