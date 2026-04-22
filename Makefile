APP=am-s3-get-checksums
CHECKSUM_APP=crc64nvmesum
PREFIX ?= /usr/local
BINDIR ?= $(PREFIX)/bin

.PHONY: all tidy build build-checksum install install-checksum test clean

all: build

tidy:
	go mod tidy

build:
	go build -o $(APP) .

build-checksum:
	go build -o $(CHECKSUM_APP) ./cmd/crc64nvmesum

install: build
	install -d $(DESTDIR)$(BINDIR)
	install -m 0755 $(APP) $(DESTDIR)$(BINDIR)/$(APP)

install-checksum: build-checksum
	install -d $(DESTDIR)$(BINDIR)
	install -m 0755 $(CHECKSUM_APP) $(DESTDIR)$(BINDIR)/$(CHECKSUM_APP)

test:
	go test ./...

clean:
	rm -f $(APP) $(CHECKSUM_APP)
