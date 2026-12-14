# Ronron: build the server for Windows, Linux and macOS.
LDFLAGS := -s -w
export CGO_ENABLED := 0

.PHONY: run test dist release clean

run:
	go run . -data ./ronron-data

test:
	go test ./...

# One file per system, named as on the GitHub release page.
dist:
	GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o dist/ronron-windows.exe .
	GOOS=linux   GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o dist/ronron-linux .
	GOOS=linux   GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o dist/ronron-linux-arm64 .
	GOOS=darwin  GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o dist/ronron-macos .
	GOOS=darwin  GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o dist/ronron-macos-intel .

# Files to attach to a GitHub release. macOS and Linux go in a .tar.gz:
# a bare download loses the "executable" bit, an archive keeps it.
release: dist
	rm -rf dist/release && mkdir -p dist/release
	cp dist/ronron-windows.exe dist/release/
	for f in ronron-linux ronron-linux-arm64 ronron-macos ronron-macos-intel; do \
		tar -C dist -czf dist/release/$$f.tar.gz $$f; \
	done

clean:
	rm -rf dist
