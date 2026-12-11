{pkgs}: let
  version = "0.22.0";
  library = pkgs.fetchurl {
    url = "https://github.com/cachix/secretspec/releases/download/v${version}/libsecretspec-x86_64-unknown-linux-gnu.so";
    hash = "sha256-1WwWHjnpe/vim4LK1SoqZXP4Kj7SLeSzwetDr9q9c6k=";
  };
in
  pkgs.runCommand "libsecretspec-${version}" {
    nativeBuildInputs = [pkgs.autoPatchelfHook];
    buildInputs = [pkgs.dbus pkgs.stdenv.cc.cc.lib];
  } ''
    install -Dm755 ${library} "$out/lib/libsecretspec.so"
    autoPatchelf "$out/lib"
  ''
