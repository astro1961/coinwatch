.PHONY: build test vet run demo clean

BIN := dist/coinwatch

build:
	mkdir -p dist
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BIN) ./cmd/coinwatch

build-all:
	mkdir -p dist
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/coinwatch ./cmd/coinwatch
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/coinwatch.exe ./cmd/coinwatch

test:
	go test -v -race ./...

vet:
	go vet ./...

run: build
	./$(BIN)

demo: build
	./$(BIN) --demo

clean:
	rm -rf dist
