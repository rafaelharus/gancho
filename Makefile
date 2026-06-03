BINARY := gancho
MODULE := github.com/rafaelharus/gancho

.PHONY: build install clean test

build:
	go build -o $(BINARY) .

install:
	go install $(MODULE)@latest

install-local:
	go install .

clean:
	rm -f $(BINARY)

test:
	go test ./...

vet:
	go vet ./...
