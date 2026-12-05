.PHONY: build fmt test
export GOCACHE := $(CURDIR)/.cache/go-build
export GOPATH := $(CURDIR)/.cache/go
export GOMODCACHE := $(CURDIR)/.cache/go-mod
export GOTOOLCHAIN := local
build:
	go build -o bin/wso-courses ./tools/courses
fmt:
	gofmt -w services tools
test:
	go test ./...
