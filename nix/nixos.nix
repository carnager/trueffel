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
    enable = lib.mkEnableOption "trüffel, which finds releases that fit your taste in music reviews";

    package = lib.mkOption {
      type = lib.types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.trueffel;
      defaultText = lib.literalExpression "trueffel.packages.\${system}.trueffel";
      description = "The trueffel package.";
    };

    user = lib.mkOption {
      type = lib.types.str;
      default = "trueffel";
      description = "User trueffel runs as. The user `trueffel` is created; another must exist.";
    };

    group = lib.mkOption {
      type = lib.types.str;
      default = "trueffel";
      description = "Group trueffel runs as. The group `trueffel` is created.";
    };

    dataDir = lib.mkOption {
      type = lib.types.path;
      default = "/var/lib/trueffel";
      description = ''
        Home of the service: the database, and in .config/trueffel the
        settings, keys and added sites.
      '';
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
        KARMA_URL = "http://127.0.0.1:5030";
      };
      description = ''
        Variables for empty settings, see the README. Secrets go in
        `environmentFile` or as `…_FILE` paths, not here: these end up in
        the Nix store.
      '';
    };

    environmentFile = lib.mkOption {
      type = lib.types.nullOr lib.types.path;
      default = null;
      example = "/run/secrets/trueffel.env";
      description = "File with more variables, `NAME=value` per line, such as secrets.";
    };

    extraPackages = lib.mkOption {
      type = lib.types.listOf lib.types.package;
      default = [ ];
      example = lib.literalExpression "[ pkgs.claude-code ]";
      description = ''
        Programs trueffel may run, such as a scoring tool (`claude`, `codex`,
        `agy`). It needs to be logged in as the service user. Ollama is
        reached over the network instead; pdftohtml and yt-dlp are included.
      '';
    };
  };

  config = lib.mkIf cfg.enable {
    environment.systemPackages = [ cfg.package ];

    users.users = lib.mkIf (cfg.user == "trueffel") {
      trueffel = {
        isSystemUser = true;
        group = cfg.group;
        home = cfg.dataDir;
      };
    };
    users.groups = lib.mkIf (cfg.group == "trueffel") { trueffel = { }; };

    systemd.tmpfiles.rules = [ "d '${cfg.dataDir}' 0750 ${cfg.user} ${cfg.group} - -" ];

    systemd.services.trueffel = {
      description = "trüffel";
      wantedBy = [ "multi-user.target" ];
      wants = [ "network-online.target" ];
      after = [ "network-online.target" ];
      path = cfg.extraPackages;
      environment = {
        HOME = cfg.dataDir;
        TRUEFFEL_DB = "${cfg.dataDir}/trueffel.db";
        TRUEFFEL_ADDR = cfg.address;
      }
      // cfg.environment;
      serviceConfig = {
        User = cfg.user;
        Group = cfg.group;
        WorkingDirectory = cfg.dataDir;
        EnvironmentFile = lib.mkIf (cfg.environmentFile != null) cfg.environmentFile;
        ExecStart = "${lib.getExe cfg.package} serve";
        Restart = "on-failure";
        NoNewPrivileges = true;
        PrivateTmp = true;
        PrivateDevices = true;
        ProtectSystem = "full";
        ProtectKernelTunables = true;
        ProtectKernelModules = true;
        ProtectControlGroups = true;
        RestrictSUIDSGID = true;
        LockPersonality = true;
      };
    };
  };
}
