.PHONY: all
all: lint test benchmark

.PHONY: lint
lint:
	./scripts/lint/lint.sh

.PHONY: test
test:
	./scripts/test/unit_test.sh

.PHONY: benchmark
benchmark:
	./scripts/benchmark/benchmark.sh

