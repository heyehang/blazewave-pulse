# Scripts Directory

This directory contains all testing and benchmarking scripts for the BlazeWave Pulse project.

## Directory Structure

```
scripts/
├── test/                          # Unit testing scripts
│   └── unit_test.sh              # Main unit test runner
├── benchmark/                     # Performance testing scripts
│   ├── benchmark.sh              # Basic performance benchmarks
└── lint/                         # Code quality automation scripts
    └── lint.sh                   # Code linting and formatting checks
```

## Usage

### Unit Tests
```bash
# Run unit tests (excludes performance tests)
make test

# Or directly
./scripts/test/unit_test.sh
```

### Performance Benchmarks
```bash
# Run basic performance benchmarks
make benchmark

# Or directly
./scripts/benchmark/benchmark.sh
```

## Output Directories

All test outputs are organized in the `scripts/out/` directory:

```
scripts/out/
├── test/                          # Unit test outputs
├── benchmark/                     # Performance test outputs

└── coverage/                      # Code coverage reports
```

## Script Features

### Unit Test Script (`scripts/test/unit_test.sh`)
- Runs all unit tests with coverage analysis
- Excludes performance tests (uses `-short` flag)
- Generates HTML coverage reports
- Supports race detection (via `ENABLE_RACE_TESTS=true`)
- Configurable coverage threshold (via `COVERAGE_THRESHOLD`)

### Benchmark Script (`scripts/benchmark/benchmark.sh`)
- Runs performance benchmarks
- Generates CPU and memory profiles
- Creates performance analysis reports
- Supports custom benchmark parameters


- Creates detailed flame graph analysis
- Configurable test parameters via environment variables

## Environment Variables

### Unit Tests
- `ENABLE_RACE_TESTS`: Enable race detection (default: false)
- `COVERAGE_THRESHOLD`: Minimum coverage percentage (default: 60)

## Code Quality Integration

The `scripts/lint/` directory contains code quality automation scripts:
- `scripts/lint/lint.sh`: Code linting and formatting checks

This organization ensures:
- All automation scripts are centralized under `scripts/`
- Clear distinction between code quality and testing scripts
- Better organization and maintainability
- Easier integration with different CI/CD systems
- Reduced coupling between different types of automation
