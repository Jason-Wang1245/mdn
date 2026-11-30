BINARY  := mdn
DIST    := dist
GOFLAGS := -trimpath
LDFLAGS := -s -w

# Targets for `make release`, as GOOS/GOARCH pairs.
PLATFORMS := darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64

.PHONY: all build install run test vet fmt release clean

all: build

## build: compile the mdn binary for the current platform
build:
	CGO_ENABLED=0 go build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o $(BINARY) .

## install: install mdn into $GOBIN (or $GOPATH/bin)
install:
	CGO_ENABLED=0 go install $(GOFLAGS) -ldflags '$(LDFLAGS)' .

## run: build and run mdn (pass arguments with ARGS="todo.md")
run: build
	./$(BINARY) $(ARGS)

## test: run all tests
test:
	go test ./...

## vet: run go vet
vet:
	go vet ./...

## fmt: format all Go source
fmt:
	gofmt -w .

## release: cross-compile for every platform in PLATFORMS into dist/
release:
	@mkdir -p $(DIST)
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; \
		out=$(DIST)/$(BINARY)-$$os-$$arch; \
		[ $$os = windows ] && out=$$out.exe; \
		echo "building $$out"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o $$out . || exit 1; \
	done

## clean: remove build output
clean:
	rm -f $(BINARY)
	rm -rf $(DIST)
