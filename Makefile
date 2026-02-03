.PHONY: all clean install

VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
PKGBASE := github.com/xd/xds/cmd

all: cmd-xds

cmd-xds:
	@echo "Building xds version: ${VERSION}"
	CGO_ENABLED=0 go build -ldflags "-w -s -X main.version=${VERSION}" -o bin/xds ${PKGBASE}/xds

clean:
	rm -rf bin/

install: cmd-xds
	cp bin/xds /usr/local/bin/xds
