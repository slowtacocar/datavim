.PHONY: build install test bench

build:
	go build -trimpath -ldflags='-s -w' -o bin/dvim ./cmd/dvim

install: build
	mkdir -p $(HOME)/.local/bin
	ln -sfn $(CURDIR)/bin/dvim $(HOME)/.local/bin/dvim

test:
	go test -race ./...

bench:
	go test -run '^$$' -bench BenchmarkTableScroll -benchmem ./internal/tui
