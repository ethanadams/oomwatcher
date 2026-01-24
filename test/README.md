# OOM Watcher Test Suite

Comprehensive test suite for OOM Watcher including unit, integration, and end-to-end tests.

## Test Structure

```
test/
├── integration/         # Integration tests (requires Docker)
├── e2e/                # End-to-end tests (requires Kind cluster)
├── helpers/            # Test utilities and helpers
├── mock-app/           # Simple Go app with pprof for testing
├── testdata/           # Test data and fixtures
│   └── memory-leaker/  # App that simulates memory leaks
├── scripts/            # Setup and utility scripts
└── docker-compose.yml  # Integration test infrastructure
```

## Running Tests

### Unit Tests

Run unit tests for all packages:

```bash
make test-unit
```

Run tests for a specific package:

```bash
make test-config    # Config package
make test-monitor   # Monitor package
make test-storage   # Storage package
make test-pruner    # Pruner package
make test-metrics   # Metrics package
```

### Integration Tests

Integration tests require Docker. They spin up a test infrastructure including:
- Mock pprof endpoint
- Dump server
- Temporary storage

```bash
make test-integration
```

**Manual control:**
```bash
# Start infrastructure
cd test && docker-compose up -d

# Run tests
go test -v ./test/integration/...

# Stop infrastructure
cd test && docker-compose down
```

### End-to-End Tests

E2E tests require a Kubernetes cluster (Kind).

```bash
# Setup Kind cluster (one time)
make setup-e2e

# Run E2E tests
make test-e2e

# Teardown cluster (when done)
make teardown-e2e
```

### All Tests

Run unit and integration tests:

```bash
make test-all
```

### Coverage Report

Generate HTML coverage report:

```bash
make test-coverage
open coverage.html
```

## Writing Tests

### Unit Tests

Unit tests should:
- Use in-memory databases (`:memory:`)
- Mock external dependencies
- Be fast and independent
- Use table-driven tests where appropriate

Example:
```go
func TestSomething(t *testing.T) {
    tests := []struct {
        name    string
        input   string
        want    string
        wantErr bool
    }{
        {"case 1", "input1", "output1", false},
        {"case 2", "input2", "output2", false},
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            got, err := Something(tt.input)
            if tt.wantErr {
                assert.Error(t, err)
            } else {
                assert.NoError(t, err)
                assert.Equal(t, tt.want, got)
            }
        })
    }
}
```

### Integration Tests

Integration tests should:
- Use real services (via Docker Compose)
- Test component interactions
- Wait for services to be ready
- Clean up after themselves

Use the helper in tests:
```go
func TestSomething(t *testing.T) {
    if testing.Short() {
        t.Skip("skipping integration test")
    }

    // Test code here
}
```

Run with: `go test -v ./test/integration/...`
Skip with: `go test -short ./test/integration/...`

### End-to-End Tests

E2E tests should:
- Use a real Kubernetes cluster
- Test complete workflows
- Deploy real workloads
- Verify system behavior

## Test Helpers

### Database Helpers

```go
import "github.com/ethan/oomwatcher/test/helpers"

// Create in-memory test database
db := helpers.SetupTestDB(t)

// Create test dump
dump := helpers.CreateTestDump(t, db, map[string]interface{}{
    "namespace": "production",
    "pod_name": "api-server",
    "memory_percent": 92.5,
    "rapid_growth": true,
    "growth_rate": &7.2,
})

// Count dumps
count := helpers.CountDumps(t, db)
```

## CI/CD

Tests run automatically on:
- Push to main branch
- Pull requests

GitHub Actions workflow: `.github/workflows/test.yml`

Jobs:
- **unit-tests** - Run all unit tests with coverage
- **integration-tests** - Run integration tests with Docker
- **lint** - Run golangci-lint
- **build** - Build binaries

## Dependencies

- Go 1.21+
- Docker (for integration tests)
- Kind (for E2E tests)
- github.com/stretchr/testify (for assertions)

Install test dependencies:
```bash
go get github.com/stretchr/testify/assert
go get github.com/stretchr/testify/require
```

## Troubleshooting

### Integration tests fail to start

**Problem:** Docker Compose fails to start services

**Solution:**
```bash
cd test
docker-compose down -v  # Clean up
docker-compose up -d --build  # Rebuild and start
docker-compose logs  # Check logs
```

### E2E tests can't find cluster

**Problem:** Kind cluster not found

**Solution:**
```bash
make setup-e2e  # Create cluster
kind get clusters  # Verify cluster exists
kubectl cluster-info --context kind-oomwatcher-test
```

### Tests are slow

**Problem:** Tests take too long

**Solutions:**
- Run only unit tests: `make test-unit`
- Run specific package: `make test-config`
- Use short mode: `go test -short ./...`
- Run tests in parallel: `go test -parallel 4 ./pkg/...`

### Coverage is low

**Problem:** Test coverage below expectations

**Solution:**
```bash
make test-coverage  # Generate report
open coverage.html  # View in browser
# Identify untested code paths
```

## Best Practices

1. **Keep tests fast** - Unit tests should run in milliseconds
2. **Use meaningful names** - Test names should describe what they test
3. **Test behavior, not implementation** - Focus on public APIs
4. **One assertion per test** - Or use subtests for multiple cases
5. **Clean up resources** - Use `t.Cleanup()` or defer
6. **Make tests deterministic** - No random data, use fixed timestamps
7. **Test error cases** - Don't just test the happy path
8. **Use test helpers** - Reduce boilerplate with helper functions

## Contributing

When adding new features:
1. Write unit tests first (TDD)
2. Add integration tests for cross-component behavior
3. Update E2E tests if user-facing functionality changed
4. Ensure all tests pass: `make test-all`
5. Check coverage: `make test-coverage`
