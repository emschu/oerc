#
# oerc, alias oer-collector
# Copyright (C) 2021-2026 emschu[aet]mailbox.org
#
# This program is free software: you can redistribute it and/or modify
# it under the terms of the GNU Affero General Public License as
# published by the Free Software Foundation, either version 3 of the
# License, or (at your option) any later version.
#
# This program is distributed in the hope that it will be useful,
# but WITHOUT ANY WARRANTY; without even the implied warranty of
# MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
# GNU Affero General Public License for more details.
#
# You should have received a copy of the GNU Affero General Public
# License along with this program.
# If not, see <https://www.gnu.org/licenses/>.
SHELL := /bin/bash

APP_VERSION_DOT = "0.27.0"
APP_VERSION_STR = "0-27-0"

GO := GO111MODULE=on go
GO_PATH = $(shell $(GO) env GOPATH)
GO_REVIVE = $(GO_PATH)/bin/revive

SCHEMATHESIS_BIN = ~/.local/bin/schemathesis

OPENAPI_TOOLS_VERSION = 5.1.1

.PHONY: all
all: help

.DEFAULT_GOAL:=help

.PHONY: help
help: ## show this help
	@grep -F -h "##" $(MAKEFILE_LIST) | grep -F -v grep | sed -e 's/\\$$//' | sed -e 's/##//'

.PHONY: clean
clean: ## clean up project
	-rm -rf bin
	-mkdir -p bin

.PHONY: setup
setup: ## install required project and (dev) dependencies
	$(GO) mod download
	$(GO) install github.com/mgechev/revive@latest
	python -m pip install --user schemathesis

.PHONY: frontend
frontend: ## build the frontend and refresh the embedded assets
	cd client; npm run build-prod
	rm -rf internal/assets/client
	cp -r client/dist/client/browser internal/assets/client

.PHONY: build
build: ## build dev version of application
	$(GO) build -race -o bin/oerc ./cmd/oerc

.PHONY: lint
lint: ## linting the code
	$(GO_REVIVE) .

.PHONY: lint-fix
lint-fix: ## lint-fix the code
	$(GO) fmt ./...
	$(GO) fix ./...

.PHONY: test
test: ## run unit, integration and api tests
	$(GO) test -v -race ./cmd/... ./internal/...

.PHONY: integration-test-prepare
integration-test-prepare: ## start (local) oerc server to run integration tests against
	@$(GO) build -race -o bin/oerc ./cmd/oerc
	@if [[ -a server.PID ]]; then kill -9 "$$(cat server.PID)" || rm server.PID || true; fi
	@bin/oerc -c internal/assets/config/.oerc.dist.yaml server & echo $$! > server.PID
	-sleep 5

.PHONY: integration-test
integration-test: ## run OpenAPI schema conformity HTTP tests
	@$(SCHEMATHESIS_BIN) --config-file schemathesis.toml run -c all --exclude-checks negative_data_rejection,positive_data_acceptance http://127.0.0.1:8080/spec/oerc-openapi3.json
	-if [[ -a server.PID ]]; then kill -9 "$$(cat server.PID)" || rm server.PID || true; fi

.PHONY: cover
cover: ## run unit tests with coverage output
	$(GO) test -race -coverprofile=cover.out -coverpkg=./cmd/...,./internal/... ./cmd/... ./internal/...
	$(GO) tool cover -html=cover.out -o cover.html

# release builds are pure Go (no cgo), so every target can be cross-compiled
.PHONY: release
release: clean frontend ## build release packages for multiple platforms (bin/<os>-<arch>/oerc)
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 $(GO) build -o bin/windows-amd64/oerc.exe -ldflags "-s -w" ./cmd/oerc
	CGO_ENABLED=0 GOOS=windows GOARCH=arm64 $(GO) build -o bin/windows-arm64/oerc.exe -ldflags "-s -w" ./cmd/oerc
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 $(GO) build -o bin/darwin-amd64/oerc -ldflags "-s -w" ./cmd/oerc
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 $(GO) build -o bin/darwin-arm64/oerc -ldflags "-s -w" ./cmd/oerc
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -o bin/linux-amd64/oerc -ldflags "-s -w" ./cmd/oerc
	CGO_ENABLED=0 GOOS=linux GOARCH=386 $(GO) build -o bin/linux-386/oerc -ldflags "-s -w" ./cmd/oerc
	CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=6 $(GO) build -o bin/linux-armv6/oerc -ldflags "-s -w" ./cmd/oerc
	CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 $(GO) build -o bin/linux-armv7/oerc -ldflags "-s -w" ./cmd/oerc
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build -o bin/linux-arm64/oerc -ldflags "-s -w" ./cmd/oerc
	CGO_ENABLED=0 GOOS=freebsd GOARCH=amd64 $(GO) build -o bin/freebsd-amd64/oerc -ldflags "-s -w" ./cmd/oerc
	CGO_ENABLED=0 GOOS=freebsd GOARCH=arm64 $(GO) build -o bin/freebsd-arm64/oerc -ldflags "-s -w" ./cmd/oerc

.PHONY: sonarscan
sonarscan: ## run sonar scanner against local sonarqube
	read -p "Enter SONAR_HOST_URL: " SONAR_HOST_URL && read -p "Enter SONAR_LOGIN: " SONAR_LOGIN && \
						docker run --rm --user="$$(id -u):$$(id -g)" \
						-e SONAR_HOST_URL=$$SONAR_HOST_URL -e SONAR_LOGIN=$$SONAR_LOGIN \
						-v "$$(pwd):/usr/src" sonarsource/sonar-scanner-cli

.PHONY: version
version: ## populate the current version defined in this make file
	sed -r -i 's/Version = "([0-9]+.[0-9]+.[0-9]+)"/Version = "'$(APP_VERSION_DOT)'"/g' internal/app/version.go
	sed -r -i 's/([0-9]+.[0-9]+.[0-9]+, License:)/'$(APP_VERSION_DOT)', License:/g' README.md
	sed -r -i 's/"version": "([0-9]+.[0-9]+.[0-9]+)"/"version": "'$(APP_VERSION_DOT)'"/g' client/package.json
	cd client; npm i;
	make frontend
