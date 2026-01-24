.PHONY: test test-unit test-integration test-e2e test-all test-verbose test-coverage clean build build-all help setup-e2e teardown-e2e

# Default target
all: test

# Run all tests
test: test-unit

# Run all tests (unit + integration)
test-all: test-unit test-integration

# Run unit tests
test-unit:
	@echo "Running unit tests..."
	@go test ./pkg/... -v

# Run tests with verbose output
test-verbose:
	@echo "Running tests with verbose output..."
	@go test -v ./pkg/...

# Run tests with coverage
test-coverage:
	@echo "Running tests with coverage..."
	@go test -v -race -coverprofile=coverage.out ./pkg/...
	@go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report generated: coverage.html"

# Run integration tests
test-integration:
	@echo "Starting test infrastructure..."
	@cd test && docker-compose up -d --build
	@echo "Waiting for services to be ready..."
	@sleep 10
	@echo "Running integration tests..."
	@go test -v -timeout 5m ./test/integration/... || (cd test && docker-compose down && exit 1)
	@echo "Stopping test infrastructure..."
	@cd test && docker-compose down
	@echo "Integration tests complete!"

# Run E2E tests
test-e2e:
	@echo "Running E2E tests..."
	@echo "Note: E2E tests require a Kind cluster. Run 'make setup-e2e' first."
	@go test -v -timeout 20m ./test/e2e/...
	@echo "E2E tests complete!"

# Setup E2E environment
setup-e2e:
	@echo "Setting up Kind cluster for E2E tests..."
	@./test/scripts/setup-kind.sh

# Teardown E2E environment
teardown-e2e:
	@echo "Tearing down Kind cluster..."
	@kind delete cluster --name oomwatcher-test || true

# Run specific package tests
test-config:
	@go test -v ./pkg/config/...

test-monitor:
	@go test -v ./pkg/monitor/...

test-storage:
	@go test -v ./pkg/storage/...

test-pruner:
	@go test -v ./pkg/pruner/...

test-metrics:
	@go test -v ./pkg/metrics/...

# Clean test cache and build artifacts
clean:
	@echo "Cleaning test cache and build artifacts..."
	@go clean -testcache
	@rm -f coverage.out coverage.html
	@rm -f oomwatcher dumpserver

# Build binaries
build:
	@echo "Building oomwatcher..."
	@go build -o oomwatcher ./cmd/oomwatcher
	@echo "Building dumpserver..."
	@go build -o dumpserver ./cmd/dumpserver

build-all: build
	@echo "Building all binaries..."
	@go build -o migrate ./cmd/migrate
	@go build -o sampleapp ./cmd/sampleapp

# Run go mod tidy
tidy:
	@echo "Running go mod tidy..."
	@go mod tidy

# Format code
fmt:
	@echo "Formatting code..."
	@go fmt ./...

# Run linter (requires golangci-lint)
lint:
	@echo "Running linter..."
	@golangci-lint run ./...

# Display help
help:
	@echo "Available targets:"
	@echo ""
	@echo "Testing:"
	@echo "  make test             - Run unit tests (default)"
	@echo "  make test-unit        - Run unit tests"
	@echo "  make test-integration - Run integration tests (requires Docker)"
	@echo "  make test-e2e         - Run E2E tests (requires Kind)"
	@echo "  make test-all         - Run unit + integration tests"
	@echo "  make test-verbose     - Run tests with verbose output"
	@echo "  make test-coverage    - Run tests with coverage report"
	@echo ""
	@echo "Package-specific tests:"
	@echo "  make test-config      - Run config package tests"
	@echo "  make test-monitor     - Run monitor package tests"
	@echo "  make test-storage     - Run storage package tests"
	@echo "  make test-pruner      - Run pruner package tests"
	@echo "  make test-metrics     - Run metrics package tests"
	@echo ""
	@echo "E2E Setup:"
	@echo "  make setup-e2e        - Setup Kind cluster for E2E tests"
	@echo "  make teardown-e2e     - Teardown Kind cluster"
	@echo ""
	@echo "Build:"
	@echo "  make build            - Build main binaries"
	@echo "  make build-all        - Build all binaries"
	@echo ""
	@echo "Maintenance:"
	@echo "  make clean            - Clean test cache and build artifacts"
	@echo "  make tidy             - Run go mod tidy"
	@echo "  make fmt              - Format code"
	@echo "  make lint             - Run linter"
	@echo "  make help             - Display this help message"
