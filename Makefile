# Ronron: build the server for Windows and Linux (and macOS).
LDFLAGS := -s -w
export CGO_ENABLED := 0

.PHONY: run test dist clean

run:
	go run . -data ./ronron-data

test:
	go test ./...

dist:
	GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o dist/ronron-windows.exe .
	GOOS=linux   GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o dist/ronron-linux .
	GOOS=darwin  GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o dist/ronron-macos .

clean:
	rm -rf dist
