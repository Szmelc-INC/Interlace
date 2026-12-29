{
  description = "Interlace: universal, modular agentic interface layer that points any AI at a project, file or program";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs = { self, nixpkgs, flake-utils }:
    flake-utils.lib.eachDefaultSystem (system:
      let
        pkgs = import nixpkgs { inherit system; };
        version = "0.1.0";
        interlace = pkgs.buildGoModule {
          pname = "interlace";
          inherit version;
          src = self;
          # Dependencies are vendored in-repo (go mod vendor), so no
          # separate vendor hash is needed.
          vendorHash = null;
          subPackages = [ "cmd/interlace" ];
          env.CGO_ENABLED = 0;
          ldflags = [ "-s" "-w" "-X main.version=${version}" ];
          nativeBuildInputs = [ pkgs.installShellFiles ];
          postInstall = ''
            install -Dm644 ${self}/LICENSE $out/share/licenses/interlace/LICENSE
            install -Dm644 ${self}/README.md $out/share/doc/interlace/README.md
            install -Dm644 ${self}/LLM-DOCS.md $out/share/doc/interlace/LLM-DOCS.md
            install -Dm644 -t $out/share/applications ${self}/packaging/desktop/szmelc-interlace.desktop
            install -Dm644 -t $out/share/icons/hicolor/scalable/apps ${self}/packaging/desktop/interlace.svg
            for s in 256 128 64 32; do
              install -Dm644 ${self}/packaging/desktop/interlace-$s.png $out/share/icons/hicolor/''${s}x$s/apps/interlace.png
            done
            installShellCompletion --cmd interlace \
              --bash <($out/bin/interlace completion bash) \
              --zsh <($out/bin/interlace completion zsh) \
              --fish <($out/bin/interlace completion fish)
          '';
          doCheck = false;
          meta = with pkgs.lib; {
            description = "Universal, modular agentic interface layer: point any AI at a project, file or program";
            homepage = "https://github.com/Szmelc-INC/Interlace";
            license = licenses.mit;
            mainProgram = "interlace";
            platforms = platforms.unix;
          };
        };
      in {
        packages.default = interlace;
        packages.interlace = interlace;

        apps.default = {
          type = "app";
          program = "${interlace}/bin/interlace";
        };

        devShells.default = pkgs.mkShell {
          packages = with pkgs; [ go gopls ];
        };
      });
}
