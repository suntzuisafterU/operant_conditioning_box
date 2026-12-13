BINARY := build/event_log_parser

.PHONY: build test clean run

build:
	@mkdir -p build
	go build -o $(BINARY) .

test:
	go test ./... -v

clean:
	rm -rf build

run: build
	./$(BINARY)
