VERSION ?= 1.1.0
# make deploy HOST=192.168.1.45 CPU=armv7
HOST    ?=
CPU     ?= mipsel
# Old Dreambox images ship an old Dropbear that only speaks ssh-rsa.
SSH_OPTS ?= -o HostKeyAlgorithms=+ssh-rsa -o PubkeyAcceptedAlgorithms=+ssh-rsa -o StrictHostKeyChecking=accept-new
SHA256SUM ?= sha256sum

# When this source was committed: a receiver whose clock says an earlier
# time has not set it yet.
BUILD_DATE := $(or $(SOURCE_DATE_EPOCH),$(shell git log -1 --format=%ct 2>/dev/null),$(shell date +%s))
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.buildDate=$(BUILD_DATE)

# One static executable per CPU family; every image of that CPU runs it.
# mipsel is soft-float, so it runs with and without an FPU. Old MIPS kernels
# (Linux 3.4) need Go 1.26.8 or newer.
MIPSEL_ENV  := GOOS=linux GOARCH=mipsle GOMIPS=softfloat CGO_ENABLED=0
ARMV7_ENV   := GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0
AARCH64_ENV := GOOS=linux GOARCH=arm64 CGO_ENABLED=0

# Release assets: stable names, so .../releases/latest/download/<name> works.
PACKAGES := dist/buketmatik_mipsel.ipk dist/buketmatik_armv7.ipk dist/buketmatik_aarch64.ipk \
            dist/buketmatik_mipsel.deb dist/buketmatik_armhf.deb dist/buketmatik_arm64.deb

.PHONY: dev test web-test binaries bin-mipsel bin-armv7 bin-aarch64 packages ipk deb \
        ipk-mipsel ipk-armv7 ipk-aarch64 deb-mipsel deb-armhf deb-arm64 release \
        deploy logs icons ui-assets clean sim sim-logs sim-stop sim-reset plugin-unit plugin-test

## dev: run locally against a fake receiver in ./dev (no OpenWebif)
dev:
	mkdir -p dev/enigma2 dev/epgimport
	go run ./cmd/buketmatik -listen :8088 -data dev/data -e2dir dev/enigma2 -epgimport-dir dev/epgimport -plugin-dir "" -picon-dir dev/picon -webif ""

test:
	go vet ./...
	go test ./...
	node --test web/*.test.mjs

## web-test: isolated responsive browser regression (requires Chrome and npx)
web-test:
	mkdir -p dist/web-test
	go build -o dist/web-test/buketmatik ./cmd/buketmatik
	BUKETMATIK_WEB_BINARY=dist/web-test/buketmatik node --test web/responsive.test.mjs

## binaries: the static receiver executables in dist/<cpu>/buketmatik
binaries: bin-mipsel bin-armv7 bin-aarch64

bin-mipsel:
	mkdir -p dist/mipsel
	$(MIPSEL_ENV) go build -trimpath -ldflags "$(LDFLAGS)" -o dist/mipsel/buketmatik ./cmd/buketmatik

bin-armv7:
	mkdir -p dist/armv7
	$(ARMV7_ENV) go build -trimpath -ldflags "$(LDFLAGS)" -o dist/armv7/buketmatik ./cmd/buketmatik

bin-aarch64:
	mkdir -p dist/aarch64
	$(AARCH64_ENV) go build -trimpath -ldflags "$(LDFLAGS)" -o dist/aarch64/buketmatik ./cmd/buketmatik

## packages: all six packages in dist/
packages: ipk deb

## ipk: opkg packages (OpenATV, OpenPLi, VTi, OpenViX, OpenBH, Egami, PurE2, OpenHDF, …)
ipk: ipk-mipsel ipk-armv7 ipk-aarch64

ipk-mipsel: bin-mipsel
	go run ./tools/mkipk -format ipk -cpu mipsel -version $(VERSION) -binary dist/mipsel/buketmatik -out dist/buketmatik_mipsel.ipk

ipk-armv7: bin-armv7
	go run ./tools/mkipk -format ipk -cpu armv7 -version $(VERSION) -binary dist/armv7/buketmatik -out dist/buketmatik_armv7.ipk

ipk-aarch64: bin-aarch64
	go run ./tools/mkipk -format ipk -cpu aarch64 -version $(VERSION) -binary dist/aarch64/buketmatik -out dist/buketmatik_aarch64.ipk

## deb: Debian packages for Dreambox DreamOS (systemd)
deb: deb-mipsel deb-armhf deb-arm64

deb-mipsel: bin-mipsel
	go run ./tools/mkipk -format deb -cpu mipsel -version $(VERSION) -binary dist/mipsel/buketmatik -out dist/buketmatik_mipsel.deb

deb-armhf: bin-armv7
	go run ./tools/mkipk -format deb -cpu armv7 -version $(VERSION) -binary dist/armv7/buketmatik -out dist/buketmatik_armhf.deb

deb-arm64: bin-aarch64
	go run ./tools/mkipk -format deb -cpu aarch64 -version $(VERSION) -binary dist/aarch64/buketmatik -out dist/buketmatik_arm64.deb

## release: dist/release/ with the six packages, installer.sh and SHA256SUMS
release: packages
	rm -rf dist/release
	mkdir -p dist/release
	cp $(PACKAGES) installer.sh dist/release/
	cd dist/release && $(SHA256SUM) $(notdir $(PACKAGES)) installer.sh > SHA256SUMS

## deploy: copy the opkg package for CPU to the receiver over SSH and install it
deploy: ipk-$(CPU)
	@test -n "$(HOST)" || { echo "usage: make deploy HOST=<receiver address> [CPU=mipsel|armv7|aarch64]"; exit 1; }
	scp -O $(SSH_OPTS) dist/buketmatik_$(CPU).ipk root@$(HOST):/tmp/buketmatik.ipk
	ssh $(SSH_OPTS) root@$(HOST) 'opkg install --force-reinstall /tmp/buketmatik.ipk && rm /tmp/buketmatik.ipk'
	@echo "Ready: http://$(HOST):8088"

logs:
	@test -n "$(HOST)" || { echo "usage: make logs HOST=<receiver address>"; exit 1; }
	ssh $(SSH_OPTS) root@$(HOST) 'tail -n 100 /tmp/buketmatik.log'

icons:
	go run ./tools/genicons

## ui-assets: redraw the TV catalog artwork (rings, plates, icons) from plugin/BuketMatik/ui_theme.py
ui-assets:
	go run ./tools/genui

clean:
	rm -rf dist

## sim: virtual Dreambox in Docker — real mipsel binary under QEMU + fake Enigma2
SIM_ARCH := $(shell docker version -f '{{.Server.Arch}}' 2>/dev/null || echo arm64)

sim: ipk-mipsel
	mkdir -p dev
	GOOS=linux GOARCH=$(SIM_ARCH) CGO_ENABLED=0 go build -o dist/fakebox ./tools/fakebox
	cp dist/buketmatik_mipsel.ipk dist/buketmatik.ipk
	docker build -f sim/Dockerfile -t buketmatik-sim .
	docker rm -f buketmatik-sim >/dev/null 2>&1 || true
	docker run -d --name buketmatik-sim -p 8088:8088 -p 8090:8090 \
		-v buketmatik-sim-data:/etc/buketmatik -v buketmatik-sim-e2:/etc/enigma2 -v buketmatik-sim-epg:/etc/epgimport \
		-v buketmatik-sim-picon:/usr/share/enigma2/picon \
		-v $(CURDIR)/dev:/media/dev:ro buketmatik-sim
	@echo "BuketMatik: http://localhost:8088   TV: http://localhost:8090"
	@echo "Web password (user admin): docker exec buketmatik-sim cat /etc/buketmatik/web-password"

sim-logs:
	docker logs -f buketmatik-sim

sim-stop:
	docker rm -f buketmatik-sim

## sim-reset: forget the virtual receiver's state (lists, playlists, settings)
sim-reset: sim-stop
	docker volume rm buketmatik-sim-data buketmatik-sim-e2 buketmatik-sim-epg buketmatik-sim-picon

PLUGIN_UNIT_TESTS := test_lifecycle.py test_catalog.py test_ui_models.py test_shell.py test_bouquet.py test_link.py test_i18n.py

# Whose Enigma2 the fakes follow, and the size of its screen.
PLUGIN_IMAGES := oea:1920 dreamos:1280 vuplus:1280 oea:3840

## plugin-unit: Python tests without a running simulator (PYTHON=python2.7 for the old images)
PYTHON ?= python3
plugin-unit:
	cd tools/plugin-harness && for i in $(PLUGIN_IMAGES); do for t in $(PLUGIN_UNIT_TESTS); do \
		echo "== $$i $$t"; \
		IMAGE=$${i%:*} DESKTOP_WIDTH=$${i#*:} PYTHONDONTWRITEBYTECODE=1 $(PYTHON) $$t || exit 1; \
	done; done

## plugin-test: Python 3 and 2.7 unit/API tests against the running `make sim`
# Both run in the simulator's network, like the plugin on a receiver: the
# service asks every other device for the web password.
plugin-test: plugin-unit
	mkdir -p dist
	docker run --rm --network container:buketmatik-sim -v "$(CURDIR)":/src:ro -v "$(CURDIR)/dist":/src/dist -w /src/tools/plugin-harness \
		-e PYTHONIOENCODING=utf-8 -e PYTHONDONTWRITEBYTECODE=1 python:3.14-slim sh -c 'python catalog_integration.py && python run.py /src/dist/plugin-preview.html'
	docker run --rm --network container:buketmatik-sim -v "$(CURDIR)":/src:ro -w /src/tools/plugin-harness \
		-e PYTHONIOENCODING=utf-8 -e PYTHONDONTWRITEBYTECODE=1 python:2.7-slim sh -c 'for t in $(PLUGIN_UNIT_TESTS) catalog_integration.py run.py; do python $$t || exit 1; done'
