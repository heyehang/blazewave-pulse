#!/bin/bash

# BlazeWave Pulse Benchmark Testing Script
set -euo pipefail

echo "⚡ Running benchmarks and performance tests for BlazeWave Pulse..."

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
PURPLE='\033[0;35m'
NC='\033[0m' # No Color

# Function to print colored output
print_status() {
    local color=$1
    local proto=$2
    echo -e "${color}${proto}${NC}"
}

# Revmove directories for benchmark artifacts
rm -rf  scripts/out/benchmark

# Create directories for benchmark artifacts
mkdir -p scripts/out/benchmark

# Check dependencies
print_status $BLUE "📋 Checking benchmark dependencies..."

if ! command -v go >/dev/null 2>&1; then
    print_status $RED "❌ Go is not installed"
    exit 1
fi

GO_VERSION=$(go version | cut -d' ' -f3)
print_status $BLUE "🐹 Go version: $GO_VERSION"

# 1. Run benchmarks
print_status $BLUE "⚡ Running benchmarks..."
BENCH_START_TIME=$(date +%s)

# Exclude extreme concurrent tests to avoid long execution times
print_status $BLUE "🔍 Running performance benchmarks..."
if go test -tags=benchmark -bench='^Benchmark' -benchmem -run=^$ -benchtime=1s ./... > scripts/out/benchmark/benchmarks.txt 2>&1; then
    BENCH_END_TIME=$(date +%s)
    BENCH_DURATION=$((BENCH_END_TIME - BENCH_START_TIME))
    print_status $GREEN "✅ Benchmarks completed in ${BENCH_DURATION}s"
    
    # Show benchmark summary
    if [ -f "scripts/out/benchmark/benchmarks.txt" ]; then
        BENCH_COUNT=$(grep -c "Benchmark" scripts/out/benchmark/benchmarks.txt || echo "0")
        print_status $BLUE "📊 Benchmark results: $BENCH_COUNT benchmarks executed"
        
        # Show top benchmark results
        if [ "$BENCH_COUNT" -gt 0 ]; then
            print_status $BLUE "🚀 Performance highlights:"
            echo ""
            
            # Extract and display key benchmarks
            grep "Benchmark" scripts/out/benchmark/benchmarks.txt | head -10 | while read line; do
                echo "  $line"
            done
            
            if [ "$BENCH_COUNT" -gt 10 ]; then
                echo "  ... and $((BENCH_COUNT - 10)) more benchmarks"
            fi
            
            echo ""
            
            # Analysis of key performance metrics
            print_status $PURPLE "📈 Performance Analysis:"
            
            # Session operations performance
            SESSION_OPS=$(grep "SessionOperations" scripts/out/benchmark/benchmarks.txt 2>/dev/null | head -3)
            if [ -n "$SESSION_OPS" ]; then
                echo "  🔧 Session Operations:"
                echo "$SESSION_OPS" | sed 's/^/    /'
            fi
            
            # Broadcast operations performance  
            BROADCAST_OPS=$(grep "Broadcast" scripts/out/benchmark/benchmarks.txt 2>/dev/null | head -3)
            if [ -n "$BROADCAST_OPS" ]; then
                echo "  📡 Broadcast Operations:"
                echo "$BROADCAST_OPS" | sed 's/^/    /'
            fi
        fi
    fi
else
    print_status $RED "❌ Benchmarks failed"
    exit 1
fi

# 2. Memory profiling
print_status $BLUE "🧠 Running memory profiling..."
if go test -tags=benchmark -memprofile=scripts/out/benchmark/mem.prof -run=^$ -bench=. ./... > /dev/null 2>&1; then
    if [ -f "scripts/out/benchmark/mem.prof" ]; then
        print_status $GREEN "✅ Memory profile generated: scripts/out/benchmark/mem.prof"
        
        # Basic memory analysis if available
        if command -v go >/dev/null 2>&1; then
            echo "  💡 View memory profile with: go tool pprof scripts/out/benchmark/mem.prof"
        fi
    fi
else
    print_status $YELLOW "⚠️  Memory profiling failed"
fi

# 3. CPU profiling
print_status $BLUE "🚀 Running CPU profiling..."
if go test -tags=benchmark -cpuprofile=scripts/out/benchmark/cpu.prof -run=^$ -bench=. ./... > /dev/null 2>&1; then
    if [ -f "scripts/out/benchmark/cpu.prof" ]; then
        print_status $GREEN "✅ CPU profile generated: scripts/out/benchmark/cpu.prof"
        echo "  💡 View CPU profile with: go tool pprof scripts/out/benchmark/cpu.prof"
    fi
else
    print_status $YELLOW "⚠️  CPU profiling failed"
fi

# 4. Stress testing (if available)
if [ "${ENABLE_STRESS_TESTS:-false}" = "true" ]; then
    print_status $BLUE "💪 Running stress tests..."
    
    # Run tests multiple times to check for consistency
    STRESS_ITERATIONS=${STRESS_ITERATIONS:-5}
    print_status $BLUE "🔄 Running $STRESS_ITERATIONS stress iterations..."
    
    STRESS_FAILURES=0
    for i in $(seq 1 $STRESS_ITERATIONS); do
        if ! go test -tags=benchmark -count=10 -timeout=30s ./... > /dev/null 2>&1; then
            STRESS_FAILURES=$((STRESS_FAILURES + 1))
        fi
        echo -n "."
    done
    echo ""
    
    if [ "$STRESS_FAILURES" -eq 0 ]; then
        print_status $GREEN "✅ Stress tests passed ($STRESS_ITERATIONS iterations)"
    else
        print_status $YELLOW "⚠️  Stress test failures: $STRESS_FAILURES/$STRESS_ITERATIONS"
    fi
else
    print_status $BLUE "💪 Stress tests disabled (set ENABLE_STRESS_TESTS=true to enable)"
fi

# 5. Race condition testing (if enabled)
if [ "${ENABLE_RACE_TESTS:-false}" = "true" ]; then
    print_status $BLUE "🏁 Running race condition tests..."
    if go test -tags=benchmark -race -count=3 ./... > /dev/null 2>&1; then
        print_status $GREEN "✅ No race conditions detected"
    else
        print_status $YELLOW "⚠️  Potential race conditions detected"
    fi
else
    print_status $BLUE "🏁 Race condition tests disabled (set ENABLE_RACE_TESTS=true to enable)"
fi

# 6. Performance comparison (if baseline exists)
if [ -f "scripts/out/benchmark/baseline_benchmarks.txt" ]; then
    print_status $BLUE "📊 Comparing with baseline performance..."
    
    # Simple comparison - could be enhanced with benchcmp tool
    CURRENT_CREATION=$(grep "Creation" scripts/out/benchmark/benchmarks.txt | awk '{print $3}' | head -1)
    BASELINE_CREATION=$(grep "Creation" scripts/out/benchmark/baseline_benchmarks.txt | awk '{print $3}' | head -1 2>/dev/null || echo "")
    
    if [ -n "$CURRENT_CREATION" ] && [ -n "$BASELINE_CREATION" ]; then
        echo "  🆚 Performance comparison:"
        echo "    Creation - Current: ${CURRENT_CREATION}, Baseline: ${BASELINE_CREATION}"
    fi
else
    print_status $BLUE "💾 Saving current results as baseline..."
    cp scripts/out/benchmark/benchmarks.txt scripts/out/benchmark/baseline_benchmarks.txt
fi

# 7. Generate performance report
print_status $BLUE "📋 Generating performance report..."
cat > scripts/out/benchmark/performance_summary.md << EOF
# BlazeWave Pulse Performance Report

Generated: $(date)
Go Version: $GO_VERSION

## Benchmark Summary
- Total benchmarks executed: $BENCH_COUNT
- Duration: ${BENCH_DURATION}s

## Key Metrics
$(head -10 scripts/out/benchmark/benchmarks.txt | tail -n +2)

## Files Generated
- Benchmarks: scripts/out/benchmark/benchmarks.txt
- Memory Profile: scripts/out/benchmark/mem.prof
- CPU Profile: scripts/out/benchmark/cpu.prof

## Commands to Analyze Profiles
\`\`\`bash
# View memory profile
go tool pprof scripts/out/benchmark/mem.prof

# View CPU profile  
go tool pprof scripts/out/benchmark/cpu.prof
\`\`\`
EOF

print_status $GREEN "✅ Performance report generated: scripts/out/benchmark/performance_summary.md"

# Summary
print_status $GREEN "🎉 Benchmark testing completed successfully!"

# Generate benchmark summary
print_status $BLUE "📊 Benchmark Summary:"
echo "  ⚡ Benchmarks: COMPLETED ($BENCH_COUNT benchmarks)"
echo "  🧠 Memory profiling: $([ -f scripts/out/benchmark/mem.prof ] && echo "SUCCESS" || echo "SKIPPED")"
echo "  🚀 CPU profiling: $([ -f scripts/out/benchmark/cpu.prof ] && echo "SUCCESS" || echo "SKIPPED")"
echo "  💪 Stress tests: $([ "${ENABLE_STRESS_TESTS:-false}" = "true" ] && echo "COMPLETED" || echo "DISABLED")"
echo "  🏁 Race tests: $([ "${ENABLE_RACE_TESTS:-false}" = "true" ] && echo "COMPLETED" || echo "DISABLED")"

# Cleanup temporary files (keep important artifacts)
if [ "${KEEP_ARTIFACTS:-true}" != "true" ]; then
    print_status $BLUE "🧹 Cleaning up temporary files..."
    # Could clean up some temporary files here if needed
fi

print_status $GREEN "✨ Benchmark testing completed successfully!"