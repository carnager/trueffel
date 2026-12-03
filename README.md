<p align="center">
  <img src="internal/server/web/icon.svg" alt="" width="96">
</p>

<h1 align="center">trüffel</h1>

<p align="center">
  Reads music reviews and finds the releases that fit your taste.
</p>

<p align="center">
  <img src="docs/covers.webp" alt="Cover wall with the best fits" width="100%">
</p>

trüffel collects reviews from music sites and Ox-Fanzine PDFs, compares them with
what you play and own, and ranks the releases. You rate them in a web UI. It is a
single Go binary with a SQLite database.

- **Reviews:** eleven sites, read once a day. More are added by their web address.
- **Taste:** play counts and collection from Last.fm, melody, MPD or Subsonic, plus
  notes in your own words.
- **Scoring:** `claude`, `codex` or `agy` on the command line, or Ollama. Started by
  you, for new reviews or again for all.
- **Listening:** Bandcamp and YouTube links, covers.

<p align="center">
  <img src="docs/list.webp" alt="List of best fits with blurbs, links and ratings" width="80%">
</p>

## Install

On Arch, with the [mooned](https://repo.mooned.de) repository set up:

    sudo pacman -Syu trueffel-git
    systemctl --user enable --now trueffel

The UI is at http://127.0.0.1:8094. There is no login, so only loopback addresses are
allowed. One of the scoring tools, logged in, or Ollama is needed. `pdftohtml` (poppler)
is used for Ox PDFs, `yt-dlp` for YouTube links.

### Release binaries

Each [release](https://github.com/carnager/trueffel/releases) has static binaries for
`x86_64` (amd64) and `aarch64` (arm64) Linux, with `trueffel.service`.

### Nix

The flake has the package (`trueffel`, with pdftohtml and yt-dlp), an overlay, and
modules for NixOS and Home Manager. Pin a release with `github:carnager/trueffel/v0.1.0`:

```nix
# flake.nix
inputs.trueffel.url = "github:carnager/trueffel";

# NixOS: a system service as user `trueffel`, at home in /var/lib/trueffel
imports = [ inputs.trueffel.nixosModules.default ];
services.trueffel = {
  enable = true;
  environment.KARMA_URL = "http://127.0.0.1:5030";
  environmentFile = "/run/secrets/trueffel.env";   # KARMA_TOKEN=…, other secrets
};

# or Home Manager: a user service
imports = [ inputs.trueffel.homeManagerModules.default ];
services.trueffel.enable = true;
```

`extraPackages` adds scoring tools such as `pkgs.claude-code` to the service. The Home
Manager service finds those in your profile and in `~/.local/bin` anyway; the system
service needs them logged in as its user, so Ollama is the easier choice there.

### From source

Needs Go 1.27 or newer.

    git clone https://github.com/carnager/trueffel
    cd trueffel
    go build -o trueffel ./cmd/trueffel
    ./trueffel serve

To start it at login, install the binary as `~/.local/bin/trueffel` and
[`contrib/trueffel.service`](contrib/trueffel.service) in `~/.config/systemd/user`, then
run `systemctl --user enable --now trueffel`.

## First steps

1. **Settings:** connect a music source or write notes about your taste, and choose the
   scoring tools.
2. **Update:** the sites are read by themselves after the start. Import Ox PDFs here.
3. **Update, Score:** rate the new reviews.
4. **Releases:** listen, then rate with `l` love, `m` meh, `n` no, `h` heard. `w` shows
   covers, `j` and `k` move, `z` undoes.

Releases in your collection are left out of the best fits.

## Review sites

Built in: Angry Metal Guy, Bearded Gentlemen, Beats Per Minute, Distorted Sound, Echoes
and Dust, Everything Is Noise, The Obelisk, Treblezine, Your Last Rites, Visions and
Ox-Fanzine.

Type the address of another site under **Update**. trüffel finds its feed, works out how
the titles are written and shows a preview. Each added site is a file in
`~/.config/trueffel/sites`, which can be shared:

```json
{
 "name": "The Obelisk",
 "feed": "https://theobelisk.net/obelisk/category/reviews/feed/",
 "titles": ["Album Review: {artist}, {album}"]
}
```

| Key | Meaning |
|---|---|
| `titles` | forms of a review's title; `{*}` is any text |
| `page` | `true` reads the text from the review page if the feed has excerpts only |
| `delay` | seconds between requests |
| `noAI` | `true` keeps titles, ratings and tags only |

A file with the name of a built-in site replaces it. New built-in sites are files in
[`internal/web/sites`](internal/web/sites).

Only text shown without a login is read, so paid Visions reviews have the opening only.
robots.txt is followed, its delay included. If a site asks for no AI input or shuts out
the readers of AI providers, as Angry Metal Guy does, its texts are not stored. Its
releases are matched by rating and by the bands among the tags, without a tool.

## Taste

| Source | Gives | Needs |
|---|---|---|
| Last.fm | plays | API key of a Pro account, or the userscript |
| melody | albums, plays | address, password |
| MPD | albums, plays (stickers `playCount`, `playcount`) | address |
| Subsonic, Navidrome, gonic | albums, plays | address, user, password |

All are only read. Last.fm gives data to keys of Pro accounts only. Without one, the
userscript linked in Settings sends each page of your library that you open in your
browser.

## Karma

With a [Karma](https://github.com/carnager/karma) daemon (Soulseek) connected under Settings, each release has a search link
(`s`) and a wish button (`a`). Results and downloads are handled in Karma. If karmad runs
on the same machine its token is read with `karmad token`.

## Scoring

Each review is scored together with your plays and owned albums of its artist and of the
bands it names. The order is the mean rank over the tools that scored a source, because
they use the score range differently. All tools count the same.

Review texts and your taste go to the provider of the chosen tool. With Ollama they stay
on its server. Reviews are untrusted text: claude runs without tools, codex and agy in
their sandbox in read-only and plan mode, all in an empty temporary directory.

Scores count as outdated when the notes or the listening history change. Old scores stay
until new ones replace them.

## Configuration

Everything is set in the UI. Keys and passwords are kept in `~/.config/trueffel`, readable
only by you, and never shown again. Variables replace empty settings:

| Variable | Meaning |
|---|---|
| `TRUEFFEL_ADDR` | listen address, default `127.0.0.1:8094` |
| `TRUEFFEL_DB` | database, default `~/.local/share/trueffel/trueffel.db` |
| `MELODY_SERVER`, `MPD_HOST`, `SUBSONIC_URL`, `SUBSONIC_USER`, `KARMA_URL` | addresses |
| `LASTFM_API_KEY`, `MELODY_PASSWORD`, `MPD_PASSWORD`, `SUBSONIC_PASSWORD`, `KARMA_TOKEN` | secrets, also as `…_FILE` |

The service reads them from `~/.config/trueffel/env`.

Links and covers (Bandcamp, Deezer) are used only if artist and album match. Looking them
up sends both names to these sites.

Other commands: `trueffel -h`.

## License

[GPL-3.0](LICENSE)
