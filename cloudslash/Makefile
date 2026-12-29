GO ?= go

.PHONY: build proto clean build-core build-worker build-author build-plugins test lint release

# Protobuf generation
proto:
	protoc --go_out=. --go_opt=paths=source_relative \
	--go-grpc_out=. --go-grpc_opt=paths=source_relative \
	sdk/shared/proto/provider.proto

# Build the Core Engine CLI & symlink shorthand
build-core:
	mkdir -p bin
	$(GO) build -o bin/cloudslash ./cmd/cloudslash-cli
	ln -sf cloudslash bin/cs

# Build the sovereign core analysis worker
build-worker:
	mkdir -p bin
	$(GO) build -o bin/cloudslash-core-worker ./cmd/cloudslash-core-worker

# Build the policy author CLI
build-author:
	mkdir -p bin
	$(GO) build -o bin/cloudslash-policy-author ./cmd/cloudslash-policy-author

# Build provider plugins from the sibling plugins/ repo (separate modules).
# The ../plugins checkout is intentionally independent: community ecosystem.
build-plugins:
	mkdir -p bin/plugins
	@for p in ../plugins/cloudslash-plugin-*/; do \
		[ -f "$$p/go.mod" ] || continue; \
		name=$$(basename "$$p"); \
		echo "==> $$name"; \
		(cd "$$p" && $(GO) build -o "../../cloudslash/bin/plugins/$$name" .) || exit 1; \
	done

# Build everything
build: build-core build-worker build-author build-plugins

# Run the test suite
test:
	$(GO) test ./...

# Run linter
lint:
	golangci-lint run

# Cross-compile, publish GitHub Release, and update wearedevilabs/homebrew-tap
# Usage: make release VERSION=v2.3.0
release:
	./scripts/release.sh $(VERSION)

# Clean up binaries
clean:
	rm -rf bin/ dist/
