BINARY := vicon
VERSION := $(shell cat VERSION)

.PHONY: build clean fmt lint test

build:
	go build -ldflags "-X main.version=$(VERSION)" -o $(BINARY) ./src

clean:
	rm -f $(BINARY)

fmt:
	gofmt -w ./src

lint:
	gofmt -l ./src
	golint -set_exit_status ./src/...

test:
	go test ./src/...
