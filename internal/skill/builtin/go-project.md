---
name: go-project
description: Working with a Go module (go.mod) — layout, build, test and common conventions. Use when the target contains go.mod or Go sources.
license: MIT
metadata:
  match-markers: go-module
  match-languages: go
  match-kinds: dir
---

## Overview
A Go project is a module rooted at `go.mod` (module path + go version + requirements). Entry points live in `cmd/NAME/main.go`; private packages in `internal/`; `vendor/` holds vendored dependencies when present.

## Usage
- Build everything: `go build ./...`; one binary: `go build -o NAME ./cmd/NAME`.
- Test: `go test ./...` (add `-race` for concurrency, `-run REGEX` to filter).
- Check: `go vet ./...`, `gofmt -l .` (lists unformatted files).
- Dependencies: `go mod tidy`; with `vendor/`, run `go mod vendor` after changing go.mod.
- Version stamping: `-ldflags "-X main.version=…"`.

## Rules
- Read go.mod first: the module path decides import paths, the go line the language version.
- Keep packages small with clear exported contracts; errors are values (`fmt.Errorf("…: %w", err)`).
- Never edit `vendor/` or generated files by hand.
