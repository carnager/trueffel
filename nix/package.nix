{
  lib,
  buildGoModule,
  poppler-utils,
  yt-dlp,
  makeWrapper,
}:
buildGoModule {
  pname = "trueffel";
  # Bumped with each release tag.
  version = "0.1.0";

  src = lib.fileset.toSource {
    root = ./..;
    fileset = lib.fileset.unions [
      ../go.mod
      ../go.sum
      ../cmd
      ../internal
      ../contrib
    ];
  };

  # Changes with go.mod: run `nix build`, take the hash it reports.
  vendorHash = "sha256-T0TEYtFCMESm1SjVd6ErS1ainqUNHlFt7zJUjztwho4=";

  subPackages = [ "cmd/trueffel" ];
  env.CGO_ENABLED = 0;
  ldflags = [
    "-s"
    "-w"
  ];

  nativeBuildInputs = [ makeWrapper ];

  # pdftohtml for Ox PDFs, yt-dlp for YouTube links. The scoring tools
  # (claude, codex, agy, or Ollama over the network) are the user's.
  postInstall = ''
    wrapProgram $out/bin/trueffel \
      --suffix PATH : ${
        lib.makeBinPath [
          poppler-utils
          yt-dlp
        ]
      }
    install -Dm644 contrib/trueffel.service $out/lib/systemd/user/trueffel.service
    substituteInPlace $out/lib/systemd/user/trueffel.service \
      --replace-fail '%h/.local/bin/trueffel' "$out/bin/trueffel"
  '';

  meta = {
    description = "Reads music reviews and finds the releases that fit your taste";
    homepage = "https://github.com/carnager/trueffel";
    license = lib.licenses.gpl3Only;
    mainProgram = "trueffel";
    platforms = lib.platforms.linux;
  };
}
