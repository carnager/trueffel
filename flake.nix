{
  description = "trüffel: reads music reviews and finds the releases that fit your taste";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
      ];
      forAll = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      packages = forAll (pkgs: rec {
        trueffel = pkgs.callPackage ./nix/package.nix { };
        default = trueffel;
      });

      overlays.default = final: _: { trueffel = final.callPackage ./nix/package.nix { }; };

      nixosModules.default = import ./nix/nixos.nix self;
      homeManagerModules.default = import ./nix/home-manager.nix self;

      devShells = forAll (pkgs: {
        default = pkgs.mkShell {
          inputsFrom = [ self.packages.${pkgs.stdenv.hostPlatform.system}.trueffel ];
          packages = [ pkgs.gopls ];
        };
      });

      formatter = forAll (pkgs: pkgs.nixfmt);
    };
}
