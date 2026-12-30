default: fmt lint install generate

GOBIN ?= $(shell go env GOPATH)/bin
BIN_DIR := $(CURDIR)/bin

build:
	go build -v ./...

# Builds into ./bin and writes dev.tfrc so Terraform uses this binary with no
# registry and no `terraform init` for this provider (developed
# offline, published only when the schema stops moving).
install: build
	mkdir -p $(BIN_DIR)
	go build -o $(BIN_DIR)/terraform-provider-vpsgb .
	printf 'provider_installation {\n  dev_overrides {\n    "vps-gb/vpsgb" = "%s"\n  }\n  direct {}\n}\n' "$(BIN_DIR)" > dev.tfrc
	@echo "export TF_CLI_CONFIG_FILE=$(CURDIR)/dev.tfrc"

lint:
	golangci-lint run

generate:
	cd tools; go generate ./...

fmt:
	gofmt -s -w -e .

test:
	go test -v -cover -timeout=300s -parallel=10 ./...

# Acceptance tests run against a real API. Use a test
# instance, never production; set VPSGB_ENDPOINT and VPSGB_TOKEN.
testacc:
	TF_ACC=1 go test -v -cover -timeout 120m ./...

.PHONY: fmt lint test testacc build install generate
