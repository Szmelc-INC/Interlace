# Maintainer: silverx <silverx@localhost>
# Arch package for Interlace. Builds from the local checkout ($startdir)
# with the vendored Go modules: no network and no GitHub auth needed.
# Usage: makepkg -si   (run from the repository root)

pkgname=interlace
pkgver=0.1.0
pkgrel=1
pkgdesc='Universal, modular agentic interface layer: point any AI at a project, file or program and get help understanding, using, documenting and developing it'
arch=('x86_64' 'aarch64')
url='https://github.com/Szmelc-INC/Interlace'
license=('MIT')
makedepends=('go')
optdepends=(
  'wrapi: default provider (free web AI chats on localhost)'
  'man-db: read programs on PATH via their man page'
)
options=('!debug')
source=()
sha256sums=()

prepare() {
  # The repo is private, so copy the checkout instead of cloning it.
  rm -rf "$srcdir/$pkgname"
  mkdir -p "$srcdir/$pkgname"
  cp -a "$startdir"/{cmd,internal,vendor,go.mod,go.sum,LICENSE,README.md} "$srcdir/$pkgname/"
}

build() {
  cd "$pkgname"
  export CGO_ENABLED=0
  go build -mod=vendor -trimpath -ldflags "-s -w -X main.version=$pkgver" -o interlace ./cmd/interlace
}

check() {
  cd "$pkgname"
  go test -mod=vendor ./...
}

package() {
  cd "$pkgname"

  install -Dm755 interlace "$pkgdir/usr/bin/interlace"
  install -Dm644 LICENSE "$pkgdir/usr/share/licenses/$pkgname/LICENSE"
  install -Dm644 README.md "$pkgdir/usr/share/doc/$pkgname/README.md"

  ./interlace completion bash | install -Dm644 /dev/stdin "$pkgdir/usr/share/bash-completion/completions/interlace"
  ./interlace completion zsh | install -Dm644 /dev/stdin "$pkgdir/usr/share/zsh/site-functions/_interlace"
  ./interlace completion fish | install -Dm644 /dev/stdin "$pkgdir/usr/share/fish/vendor_completions.d/interlace.fish"
}
