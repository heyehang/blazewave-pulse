#!/bin/bash

# BlazeWave Pulse Unit Testing Script
set -euo pipefail

echo "🧪 Running unit tests for BlazeWave Pulse..."

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# Function to print colored output
print_status() {
    local color=$1
    local proto=$2
    echo -e "${color}${proto}${NC}"
}

# Create directories for test artifacts
mkdir -p scripts/out/test scripts/out/coverage

# Check dependencies
print_status $BLUE "📋 Checking test dependencies..."

if ! command -v go >/dev/null 2>&1; then
    print_status $RED "❌ Go is not installed"
    exit 1
fi

GO_VERSION=$(go version | cut -d' ' -f3)
print_status $BLUE "🐹 Go version: $GO_VERSION"

# 1. Build check
print_status $BLUE "🔨 Build check..."
if go build ./...; then
    print_status $GREEN "✅ Build successful"
else
    print_status $RED "❌ Build failed"
    exit 1
fi

# 2. Run unit tests with coverage
print_status $BLUE "🧪 Running unit tests with coverage..."
TEST_START_TIME=$(date +%s)

# Run tests without race detector by default (can be enabled via environment variable)
# Use short mode to exclude performance tests
if [ "${ENABLE_RACE_TESTS:-false}" = "true" ]; then
    TEST_ARGS="-v -race -short -coverprofile=scripts/out/coverage/coverage.out -covermode=atomic"
    print_status $BLUE "🏁 Race detection enabled"
else
    TEST_ARGS="-v -short -coverprofile=scripts/out/coverage/coverage.out -covermode=atomic"
fi

print_status $BLUE "⚡ Short mode enabled (excluding performance tests)"

if go test $TEST_ARGS ./...; then
    TEST_END_TIME=$(date +%s)
    TEST_DURATION=$((TEST_END_TIME - TEST_START_TIME))
    print_status $GREEN "✅ All tests passed in ${TEST_DURATION}s"
else
    print_status $RED "❌ Tests failed"
    exit 1
fi

# 3. Generate coverage report
print_status $BLUE "📊 Generating coverage report..."
if [ -f "scripts/out/coverage/coverage.out" ]; then
    # Generate HTML coverage report
    go tool cover -html=scripts/out/coverage/coverage.out -o scripts/out/coverage/coverage.html
    
    # Get coverage percentage
    COVERAGE=$(go tool cover -func=scripts/out/coverage/coverage.out | tail -1 | awk '{print $3}')
    print_status $GREEN "📈 Test coverage: $COVERAGE"
    
    # Coverage threshold check
    COVERAGE_NUM=$(echo $COVERAGE | sed 's/%//')
    THRESHOLD=${COVERAGE_THRESHOLD:-60}
    
    # Use bc if available, otherwise use simple comparison
    if command -v bc >/dev/null 2>&1; then
        if (( $(echo "$COVERAGE_NUM >= $THRESHOLD" | bc -l) )); then
            print_status $GREEN "✅ Coverage above threshold ($THRESHOLD%)"
        else
            print_status $YELLOW "⚠️  Coverage below threshold ($THRESHOLD%): $COVERAGE"
        fi
    else
        # Fallback for systems without bc
        COVERAGE_INT=${COVERAGE_NUM%.*}
        if [ "$COVERAGE_INT" -ge "$THRESHOLD" ]; then
            print_status $GREEN "✅ Coverage above threshold ($THRESHOLD%)"
        else
            print_status $YELLOW "⚠️  Coverage below threshold ($THRESHOLD%): $COVERAGE"
        fi
    fi
else
    print_status $YELLOW "⚠️  No coverage file generated"
fi

# 4. Test file analysis
print_status $BLUE "📋 Test suite analysis..."
# Exclude performance tests from unit test count
TOTAL_TESTS=$(grep -r "func Test" --include="*_test.go" . 2>/dev/null | grep -v "Test.*Concurrent" | wc -l | tr -d ' ')
TEST_FILES=$(find . -name "*_test.go" | wc -l | tr -d ' ')
SOURCE_FILES=$(find . -name "*.go" -not -name "*_test.go" | wc -l | tr -d ' ')

echo "  - Unit tests: $TOTAL_TESTS"
echo "  - Test files: $TEST_FILES"
echo "  - Source files: $SOURCE_FILES"

if [ "$SOURCE_FILES" -gt 0 ]; then
    if command -v bc >/dev/null 2>&1; then
        TEST_RATIO=$(echo "scale=2; $TEST_FILES / $SOURCE_FILES" | bc)
    else
        TEST_RATIO="~$((TEST_FILES * 100 / SOURCE_FILES))%"
    fi
    echo "  - Test file ratio: $TEST_RATIO"
fi

# 5. Verify critical test coverage
print_status $BLUE "🎯 Verifying critical component test coverage..."
CORE_TEST_FILES=(
    "blaze_wave_pulse_test.go"
    "session_test.go" 
    "session_messaging_test.go"
    "manager_test.go"
    "bucket_test.go"
    "ring_test.go"
    "message_test.go"
    "event_test.go"
    "config_test.go"
    "key_test.go"
    # Note: Performance tests are excluded as they require special handling
)

EXISTING_TESTS=0
for test_file in "${CORE_TEST_FILES[@]}"; do
    if [ -f "$test_file" ]; then
        EXISTING_TESTS=$((EXISTING_TESTS + 1))
    fi
done

print_status $GREEN "✅ Found $EXISTING_TESTS/${#CORE_TEST_FILES[@]} critical test files"

# Summary
print_status $GREEN "🎉 Unit tests completed successfully!"

# Generate test summary
print_status $BLUE "📊 Test Summary:"
echo "  ✅ Unit tests: PASSED ($TOTAL_TESTS tests)"
echo "  ✅ Coverage: ${COVERAGE:-N/A}"
echo "  ✅ Build: SUCCESS"
echo "  ✅ Test files: $EXISTING_TESTS/${#CORE_TEST_FILES[@]} critical components"
echo "  ⚡ Performance tests: EXCLUDED (use 'make benchmark' to run)"

print_status $GREEN "✨ Unit testing completed successfully!"

# Exit with error if coverage is too low and threshold is enforced
if [ -n "${COVERAGE_THRESHOLD:-}" ] && [ -n "${COVERAGE_NUM:-}" ]; then
    THRESHOLD=${COVERAGE_THRESHOLD:-60}
    if command -v bc >/dev/null 2>&1; then
        if (( $(echo "$COVERAGE_NUM < $THRESHOLD" | bc -l) )); then
            print_status $RED "❌ Coverage $COVERAGE below required threshold $THRESHOLD%"
            exit 1
        fi
    else
        COVERAGE_INT=${COVERAGE_NUM%.*}
        if [ "$COVERAGE_INT" -lt "$THRESHOLD" ]; then
            print_status $RED "❌ Coverage $COVERAGE below required threshold $THRESHOLD%"
            exit 1
        fi
    fi
fi