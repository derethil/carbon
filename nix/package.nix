{
  perSystem = {pkgs, ...}: let
    secretspecLibrary = import ./secretspec-library.nix {inherit pkgs;};

    package = (pkgs.buildGoModule.override {go = pkgs.go_1_27;}) {
      pname = "carbon";
      version = "dev";
      src = pkgs.lib.fileset.toSource {
        root = ../.;
        fileset = pkgs.lib.fileset.unions [
          ../cmd
          ../internal
          ../go.mod
          ../go.sum
          ../main.go
        ];
      };
      # The SDK's optional embedded libraries are absent from its Go module.
      proxyVendor = true;
      vendorHash = "sha256-In/7VrVKQoK+GF/lAe2eorZcqgYHKC2DSurVS2GMakg=";

      nativeBuildInputs = [pkgs.makeWrapper];
      postFixup = ''
        wrapProgram "$out/bin/carbon" \
          --prefix PATH : ${pkgs.lib.makeBinPath [pkgs.chromium]} \
          --set-default SECRETSPEC_FFI_LIB "${secretspecLibrary}/lib/libsecretspec.so"
      '';

      meta.mainProgram = "carbon";
    };
  in {
    packages = {
      default = package;
      carbon = package;
    };
  };
}
