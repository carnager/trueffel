self:
{
  config,
  lib,
  pkgs,
  ...
}:
let
  cfg = config.services.trueffel;
in
{
  options.services.trueffel = {
    enable = lib.mkEnableOption "trüffel as a user service";

    package = lib.mkOption {
      type = lib.types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.trueffel;
      defaultText = lib.literalExpression "trueffel.packages.\${system}.trueffel";
      description = "The trueffel package.";
    };

    address = lib.mkOption {
      type = lib.types.str;
      default = "127.0.0.1:8094";
      description = ''
        Where the web UI listens. There is no login, so only loopback
        addresses are allowed.
      '';
    };

    environment = lib.mkOption {
      type = lib.types.attrsOf lib.types.str;
      default = { };
      example = {
        MELODY_SERVER = "http://127.0.0.1:8080";
        MELODY_PASSWORD_FILE = "/run/secrets/melody";
      };
      description = ''
        Variables for empty settings, see the README. Secrets go in
        `environmentFile`, ~/.config/trueffel/env or as `…_FILE` paths, not
        here: these end up in the Nix store.
      '';
    };

    environmentFile = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      description = ''
        File with more variables, `NAME=value` per line. ~/.config/trueffel/env
        is read in any case, if it exists.
      '';
    };

    extraPackages = lib.mkOption {
      type = lib.types.listOf lib.types.package;
      default = [ ];
      example = lib.literalExpression "[ pkgs.claude-code ]";
      description = ''
        Programs trueffel may run, such as a scoring tool. Those in your
        profile and in ~/.local/bin are found anyway.
      '';
    };
  };

  config = lib.mkIf cfg.enable {
    home.packages = [ cfg.package ];

    systemd.user.services.trueffel = {
      Unit = {
        Description = "trüffel";
        Wants = [ "network-online.target" ];
        After = [ "network-online.target" ];
      };
      Service = {
        Environment = lib.mapAttrsToList (n: v: "${n}=${v}") (
          {
            TRUEFFEL_ADDR = cfg.address;
            # A user service sees few programs; the scoring tools are
            # usually in the profile.
            PATH = lib.concatStringsSep ":" [
              (lib.makeBinPath cfg.extraPackages)
              "${config.home.profileDirectory}/bin"
              "/run/current-system/sw/bin"
              "/usr/local/bin"
              "/usr/bin"
            ];
          }
          // cfg.environment
        );
        EnvironmentFile = [
          "-%h/.config/trueffel/env"
        ]
        ++ lib.optional (cfg.environmentFile != null) cfg.environmentFile;
        ExecStart = "${lib.getExe cfg.package} serve";
        Restart = "on-failure";
      };
      Install.WantedBy = [ "default.target" ];
    };
  };
}
