.PHONY: help build test test-integration vet fmt-check coverage check-baseline

COVERAGE_MIN ?= 80
VERSION ?=

help:
	@printf '%s\n' 'Targets: build test test-integration vet fmt-check coverage check-baseline' \
	  '  make coverage [COVERAGE_MIN=80]  Run tests and enforce total coverage' \
	  '  make test-integration            Run integration-tagged scaffold tests'

build:
	@mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags '$(if $(VERSION),-X github.com/vibed-coded/gantry/internal/cli.releaseVersion=$(VERSION),)' -o bin/gantry ./cmd/gantry

test:
	go test -count=1 -race -cover ./...

test-integration:
	go test -count=1 -race -tags=integration -run '^TestIntegration' ./...

vet:
	go vet ./...
	go vet -tags=integration ./...
	go vet -tags=realhc ./...

fmt-check:
	@files="$$(gofmt -l $$(git ls-files '*.go'))"; \
	  if [ -n "$$files" ]; then printf 'Run gofmt on:\n%s\n' "$$files"; exit 1; fi

coverage:
	@rm -rf coverage
	@mkdir -p coverage
	go test -count=1 -race -coverprofile=coverage/coverage.out ./...
	@report="$$(go tool cover -func=coverage/coverage.out)" && \
	  printf '%s\n' "$$report" && \
	  printf '%s\n' "$$report" | awk -v minimum='$(COVERAGE_MIN)' ' \
	    $$1 == "total:" { total = $$3; sub(/%$$/, "", total) } \
	    END { \
	      if (minimum !~ /^[0-9]+([.][0-9]+)?$$/ || minimum + 0 > 100) { \
	        print "COVERAGE_MIN must be a number from 0 to 100"; exit 1 \
	      } \
	      if (total == "") { print "Coverage total not found"; exit 1 } \
	      if (total + 0 < minimum + 0) { \
	        printf "Total coverage %s%% is below required %s%%\n", total, minimum; exit 1 \
	      } \
	      printf "Total coverage %s%% meets required %s%%\n", total, minimum \
	    }'

check-baseline:
	./scripts/check-baseline.sh
	./tests/check-baseline.sh
