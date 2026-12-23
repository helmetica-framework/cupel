{
  description = "Cupel: diff the rendered manifests of two Helm charts or claim sources";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" "x86_64-darwin" "aarch64-darwin" ];
      forAll = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      packages = forAll (pkgs: rec {
        cupel = pkgs.buildGoModule {
          pname = "cupel";
          version = self.shortRev or "dirty";
          src = self;
          # Changes whenever go.sum does: `nix build` prints the new value.
          vendorHash = "sha256-ADTez3IWAiQRuZ2s0sh28YPuNrKh1xqK5Z5ZqZFgZyU=";
          env.CGO_ENABLED = 0;
          subPackages = [ "." ];
          meta = {
            description = "Diff the rendered manifests of two Helm charts or claim sources";
            homepage = "https://docs.helmetica.io/cupel/";
            license = pkgs.lib.licenses.bsd3;
            mainProgram = "cupel";
          };
        };
        default = cupel;
      });
    };
}
