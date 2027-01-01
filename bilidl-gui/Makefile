VERSION ?= 0.0.10
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: test build dist-windows clean

test:
	go test ./...

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/bilidl-gui .

dist-windows:
	@mkdir -p dist
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS) -H=windowsgui" -o dist/bilidl-gui-windows-amd64.exe .
	@ls -lh dist/bilidl-gui-windows-amd64.exe

clean:
	rm -rf dist