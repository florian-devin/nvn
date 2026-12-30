# Public website

A static page, with no build step: `index.html`, its fonts and its
recordings. The `Website` workflow deploys this folder to GitHub Pages when a
change reaches `main`. It is not part of the nvn binary or release archives.

- **Preview**: `python3 -m http.server -d site 8000`, then open
  <http://localhost:8000>.
- **Check**: `make check-site` (missing or unused files, anything loaded from
  another host, mixed version numbers).
- **After a release**: replace the version number everywhere in
  `index.html`, and update the archive sizes in the download list.
- **Recordings** (`media/`): each clip has an AV1 `.webm`, an H.264 `.mp4` for
  browsers without AV1 (some Safari versions) and a `.jpg` poster. They show
  synthetic circuits only; never record a real design. Keep clips small, since
  every version stays in the git history.
- **Agent demo** (`chat`): real VS Code and real nvn output, with agent
  replies written in advance. The page says so; keep that note if the clip is
  recorded the same way again.

Fonts: Hanken Grotesk and JetBrains Mono, latin subset, from npm
`@fontsource-variable`, under the SIL Open Font License 1.1 (`fonts/*-OFL.txt`).
