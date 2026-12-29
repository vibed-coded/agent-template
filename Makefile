.PHONY: help build test vet fmt-check coverage check-baseline

BASE_REF ?= origin/main
VERSION ?=

help:
	@printf '%s\n' 'Targets: build test vet fmt-check coverage check-baseline' \
	  '  make coverage BASE_REF=origin/main  Measure changed Go source lines'

build:
	@mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags '$(if $(VERSION),-X github.com/vibed-coded/gantry/internal/cli.releaseVersion=$(VERSION),)' -o bin/gantry ./cmd/gantry

test:
	go test -count=1 -race -cover ./...

vet:
	go vet ./...

fmt-check:
	@files="$$(gofmt -l $$(git ls-files '*.go'))"; \
	  if [ -n "$$files" ]; then printf 'Run gofmt on:\n%s\n' "$$files"; exit 1; fi

coverage:
	@rm -rf coverage
	@mkdir -p coverage
	go test -count=1 -coverpkg=./... -coverprofile=coverage/cover.out ./...
	go run ./cmd/coverreport -base '$(BASE_REF)' -profile coverage/cover.out -out coverage

check-baseline:
	./scripts/check-baseline.sh
	./tests/check-baseline.sh
