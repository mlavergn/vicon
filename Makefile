BINARY := vicon

.PHONY: build clean fmt lint test

build:
	go build -o $(BINARY) ./src

clean:
	rm -f $(BINARY)

fmt:
	gofmt -w ./src

lint:
	gofmt -l ./src
	golint -set_exit_status ./src/...

test:
	go test ./src/...
