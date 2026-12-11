{inputs, ...}: {
  perSystem = {pkgs, ...}: {
    devShells.default = inputs.devenv.lib.mkShell {
      inherit inputs pkgs;

      modules = [
        {
          languages.go = {
            enable = true;
            package = pkgs.go_1_27;
          };

          packages = with pkgs; [
            chromium
            just
            secretspec
          ];
        }
      ];
    };
  };
}
