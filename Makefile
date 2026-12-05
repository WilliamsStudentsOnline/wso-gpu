.PHONY: build build-linux run-dev fmt test
export GOCACHE := $(CURDIR)/.cache/go-build
export GOPATH := $(CURDIR)/.cache/go
export GOMODCACHE := $(CURDIR)/.cache/go-mod
export GOTOOLCHAIN := local

build:
	go build -o bin/wso-gpu ./server/cmd

build-linux:
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o wso-gpu_linux ./server/cmd

run-dev:
	go run ./server/cmd -development

fmt:
	gofmt -w config lib server services

test:
	go test ./...
