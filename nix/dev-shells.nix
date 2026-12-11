{inputs, ...}: {
  perSystem = {
    config,
    pkgs,
    ...
  }: let
    secretspecLibrary = import ./secretspec-library.nix {inherit pkgs;};
  in {
    devShells.default = inputs.devenv.lib.mkShell {
      inherit inputs pkgs;

      modules = [
        {
          languages.go = {
            enable = true;
            package = pkgs.go_1_27;
          };

          env.SECRETSPEC_FFI_LIB = "${secretspecLibrary}/lib/libsecretspec.so";

          outputs.carbon = config.packages.carbon;

          scripts.carbon.exec = ''
            cd "$DEVENV_ROOT" && exec go run . "$@"
          '';

          packages = with pkgs; [
            chromium
            just
          ];
        }
      ];
    };
  };
}
