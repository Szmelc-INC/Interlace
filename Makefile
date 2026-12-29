BINARY   := interlace
VERSION  ?= $(patsubst v%,%,$(shell git describe --tags --always --dirty 2>/dev/null || echo dev))
PREFIX   ?= $(HOME)/.local
DESTDIR  ?=
SHARE    := $(DESTDIR)$(PREFIX)/share
ICONS    := $(SHARE)/icons/hicolor
LAUNCHER := szmelc-interlace.desktop
# DESKTOP=1 makes `make install` also put a shortcut on your desktop.
DESKTOP  ?=

.PHONY: build test install desktop-shortcut

build:
	CGO_ENABLED=0 go build -mod=vendor -trimpath -buildvcs=false -ldflags "-s -w -X main.version=$(VERSION)" -o $(BINARY) ./cmd/interlace

test:
	go vet ./...
	go test -mod=vendor ./...

# Binary, completions, license, docs, icon and menu entry under $(DESTDIR)$(PREFIX).
install: build
	install -Dm755 $(BINARY) "$(DESTDIR)$(PREFIX)/bin/$(BINARY)"
	install -Dm644 LICENSE "$(SHARE)/licenses/$(BINARY)/LICENSE"
	install -Dm644 README.md LLM-DOCS.md -t "$(SHARE)/doc/$(BINARY)"
	install -d "$(SHARE)/bash-completion/completions" "$(SHARE)/zsh/site-functions" "$(SHARE)/fish/vendor_completions.d" "$(SHARE)/applications"
	./$(BINARY) completion bash > "$(SHARE)/bash-completion/completions/interlace"
	./$(BINARY) completion zsh > "$(SHARE)/zsh/site-functions/_interlace"
	./$(BINARY) completion fish > "$(SHARE)/fish/vendor_completions.d/interlace.fish"
	# Full path in Exec: the PATH of a desktop session may lack $(PREFIX)/bin.
	sed -E '/^(Try)?Exec=/s,=interlace,=$(PREFIX)/bin/interlace,' packaging/desktop/$(LAUNCHER) > "$(SHARE)/applications/$(LAUNCHER)"
	install -Dm644 packaging/desktop/interlace.svg "$(ICONS)/scalable/apps/interlace.svg"
	for s in 256 128 64 32; do install -Dm644 packaging/desktop/interlace-$$s.png "$(ICONS)/$${s}x$$s/apps/interlace.png" || exit 1; done
	@if [ "$(DESKTOP)" = 1 ]; then $(MAKE) --no-print-directory desktop-shortcut; fi

# Copies the installed launcher (also the one of the Arch package) to your desktop.
desktop-shortcut:
	@for d in "$(SHARE)" /usr/share; do \
	  src="$$d/applications/$(LAUNCHER)"; [ -f "$$src" ] && break; src=; \
	done; \
	[ -n "$$src" ] || { echo "launcher not installed; run 'make install' first" >&2; exit 1; }; \
	dir=$$(xdg-user-dir DESKTOP 2>/dev/null); dir=$${dir:-$$HOME/Desktop}; \
	install -Dm755 "$$src" "$$dir/$(LAUNCHER)" && echo "shortcut: $$dir/$(LAUNCHER)"
