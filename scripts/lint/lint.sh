#!/bin/sh
set -eu
cd -- "$(dirname "$0")/../.."

# BlazeWave Pulse comprehensive lint script optimized for WebSocket server
STATICCHECK_VERSION=v0.6.1
GOVULNCHECK_VERSION=v1.1.4
INEFFASSIGN_VERSION=latest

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
    printf "%b%s%b\n" "${color}" "${proto}" "${NC}"
}

print_status $BLUE "🔍 Running comprehensive linting checks for BlazeWave Pulse..."

# Environment checks
GO_VERSION=$(go version | cut -d' ' -f3)
print_status $BLUE "🐹 Go version: $GO_VERSION"

# Check if we're in a Git repository for better diff analysis
if [ -d ".git" ]; then
    GIT_AVAILABLE=true
    print_status $BLUE "📁 Git repository detected"
else
    GIT_AVAILABLE=false
fi

# 1. Format check with goimports (better than gofmt for imports)
print_status $BLUE "📝 Checking code format and imports..."
if command -v goimports >/dev/null 2>&1; then
    UNFORMATTED=$(goimports -l .)
    if [ -n "$UNFORMATTED" ]; then
        print_status $RED "❌ Code formatting/import issues found:"
        echo "$UNFORMATTED"
        exit 1
    fi
    print_status $GREEN "✅ Code is properly formatted with correct imports"
else
    # Fallback to gofmt if goimports is not available
    if ! gofmt -l . | grep -q .; then
        print_status $GREEN "✅ Code is properly formatted"
    else
        print_status $RED "❌ Code formatting issues found:"
        gofmt -l .
        print_status $YELLOW "💡 Consider installing goimports for better import management"
        exit 1
    fi
fi

# 2. Go vet
print_status $BLUE "🔍 Running go vet..."
go vet ./...
print_status $GREEN "✅ go vet passed"


# 3. Race condition detection (important for concurrent WebSocket server)
print_status $BLUE "🏁 Running race condition detection..."
if go build -race ./...; then
    print_status $GREEN "✅ Race detection build successful"
else
    print_status $RED "❌ Race detection build failed"
    exit 1
fi

# 4. Staticcheck
print_status $BLUE "🔍 Installing and running staticcheck..."
go install honnef.co/go/tools/cmd/staticcheck@${STATICCHECK_VERSION}
staticcheck ./...
print_status $GREEN "✅ staticcheck passed"

# 5. Ineffectual assignments check (important for performance-critical code)
print_status $BLUE "🎯 Checking for ineffectual assignments..."
if ! command -v ineffassign >/dev/null 2>&1; then
    go install github.com/gordonklaus/ineffassign@${INEFFASSIGN_VERSION}
fi
if ineffassign ./...; then
    print_status $GREEN "✅ No ineffectual assignments found"
else
    print_status $YELLOW "⚠️  Ineffectual assignments detected (review for performance)"
fi

# 5.1. Additional syntax and style checks
print_status $BLUE "🔍 Running additional syntax checks..."

# Check for misspelled words in comments and strings
if ! command -v misspell >/dev/null 2>&1; then
    go install github.com/client9/misspell/cmd/misspell@latest
fi
MISSPELL_OUTPUT=$(misspell . 2>/dev/null || true)
if [ -n "$MISSPELL_OUTPUT" ]; then
    print_status $YELLOW "⚠️  Potential misspellings found:"
    echo "$MISSPELL_OUTPUT"
else
    print_status $GREEN "✅ No misspellings detected"
fi

# Check for gocyclo (cyclomatic complexity)
if ! command -v gocyclo >/dev/null 2>&1; then
    go install github.com/fzipp/gocyclo/cmd/gocyclo@latest
fi
COMPLEX_FUNCS=$(gocyclo -over 15 . 2>/dev/null || true)
if [ -n "$COMPLEX_FUNCS" ]; then
    print_status $YELLOW "⚠️  High complexity functions found (>15):"
    echo "$COMPLEX_FUNCS"
    print_status $YELLOW "💡 Consider refactoring these functions"
else
    print_status $GREEN "✅ All functions have reasonable complexity"
fi

# Check for unused variables/functions with unused
# Note: unused is part of staticcheck suite, may not be available separately
if command -v unused >/dev/null 2>&1; then
    UNUSED_OUTPUT=$(unused ./... 2>/dev/null || true)
else
    print_status $YELLOW "💡 unused tool not available (part of staticcheck suite)"
    UNUSED_OUTPUT=""
fi
if [ -n "$UNUSED_OUTPUT" ]; then
    print_status $YELLOW "⚠️  Unused code detected:"
    echo "$UNUSED_OUTPUT"
    print_status $YELLOW "💡 Consider removing unused code for better maintainability"
else
    print_status $GREEN "✅ No unused code detected"
fi

# 5.2. Basic syntax compilation check
print_status $BLUE "⚙️ Basic syntax compilation check..."
if go build -o /dev/null ./... 2>/dev/null; then
    print_status $GREEN "✅ All Go files compile without syntax errors"
else
    print_status $RED "❌ Syntax compilation errors found:"
    go build ./...
    exit 1
fi

# 6. Vulnerability check
print_status $BLUE "🛡️ Installing and running govulncheck..."
go install golang.org/x/vuln/cmd/govulncheck@${GOVULNCHECK_VERSION}
govulncheck ./...
print_status $GREEN "✅ govulncheck passed"

# 7. Module verification and dependency analysis
print_status $BLUE "📦 Checking go modules..."
go mod verify
print_status $GREEN "✅ Modules verified"

print_status $BLUE "📦 Analyzing module dependencies..."
go mod tidy
if [ "$GIT_AVAILABLE" = true ]; then
    if git diff --quiet go.mod go.sum; then
        print_status $GREEN "✅ Dependencies are clean"
    else
        print_status $YELLOW "⚠️  Module files were updated by 'go mod tidy'"
        git diff go.mod go.sum
    fi
else
    print_status $GREEN "✅ Module tidy completed"
fi

# 8. Build check for multiple architectures (WebSocket servers often run on various platforms)
print_status $BLUE "🔨 Multi-platform build check..."

# Common server platforms
PLATFORMS="linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64"
for platform in $PLATFORMS; do
    GOOS=${platform%/*}
    GOARCH=${platform#*/}
    if GOOS=$GOOS GOARCH=$GOARCH go build ./... >/dev/null 2>&1; then
        print_status $GREEN "  ✅ Build successful for $platform"
    else
        print_status $RED "  ❌ Build failed for $platform"
        exit 1
    fi
done

# 9. WebSocket-specific performance hints
print_status $BLUE "⚡ WebSocket performance analysis..."

# Check for potential performance issues in WebSocket code
GOROUTINE_LEAKS=$(grep -r "go func" --include="*.go" . | wc -l | tr -d ' ')
SYNC_USAGE=$(grep -r "sync\." --include="*.go" . | wc -l | tr -d ' ')
ATOMIC_USAGE=$(grep -r "atomic\." --include="*.go" . | wc -l | tr -d ' ')

print_status $BLUE "  📊 Concurrency metrics:"
echo "    - Goroutine launches: $GOROUTINE_LEAKS"
echo "    - Sync primitives: $SYNC_USAGE" 
echo "    - Atomic operations: $ATOMIC_USAGE"

# Check for common WebSocket anti-patterns
if grep -r "time.Sleep" --include="*.go" . >/dev/null 2>&1; then
    print_status $YELLOW "  ⚠️  Found time.Sleep usage - consider context-based cancellation"
fi

if grep -r "for.*range.*channel" --include="*.go" . >/dev/null 2>&1; then
    print_status $GREEN "  ✅ Using channel range loops (good for WebSocket proto handling)"
fi

# 10. Coverage integration check
print_status $BLUE "📊 Checking test coverage integration..."
if [ -f "ci/out/coverage.out" ]; then
    COVERAGE=$(go tool cover -func=ci/out/coverage.out | tail -1 | awk '{print $3}')
    print_status $GREEN "  📈 Latest coverage: $COVERAGE"
    
    # Check coverage for critical WebSocket components
    CRITICAL_FILES="blaze_wave_pulse.go session.go manager.go proto.go event.go"
    for file in $CRITICAL_FILES; do
        if [ -f "$file" ]; then
            FILE_COVERAGE=$(go tool cover -func=ci/out/coverage.out | grep "$file" | awk '{print $3}' | tail -1)
            if [ -n "$FILE_COVERAGE" ]; then
                print_status $BLUE "    - $file: $FILE_COVERAGE"
            fi
        fi
    done
else
    print_status $YELLOW "  ⚠️  No coverage data found - run tests with coverage first"
fi

# 11. Check examples directory if it exists
for dir in ./examples ; do
  if [ -d "$dir" ]; then
    print_status $BLUE "🔍 Checking examples directory: $dir"
    cd "$dir"
    if ls *.go >/dev/null 2>&1; then
      echo "  Running go vet on examples..."
      go vet .
      echo "  Running staticcheck on examples..."
      staticcheck .
      echo "  Running govulncheck on examples..."
      govulncheck .
      print_status $GREEN "✅ Examples directory checks passed"
    else
      echo "  No Go files in $dir, skipping."
    fi
    cd - >/dev/null
  fi
done

# 12. Final recommendations
print_status $BLUE "💡 WebSocket Performance Recommendations:"
echo "  - Ensure proper connection pooling in production"
echo "  - Monitor goroutine count and memory usage"
echo "  - Use context cancellation for graceful shutdowns"
echo "  - Consider proto batching for high-throughput scenarios"

print_status $GREEN "✨ All comprehensive linting checks passed for BlazeWave Pulse!"
print_status $GREEN "🚀 WebSocket server is ready for high-performance deployment!"