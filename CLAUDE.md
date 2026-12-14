# Agent Instructions for maXwell IRC

## Versioning

- Use the latest stable version of any runtime, language, tool, or library dependency, **but only after it has passed the supply-chain checks below**. Never install or bump "latest" blindly.
- If an outdated version is encountered, check whether the update is worth taking (security fix, needed feature) and vet it first. Do not upgrade proactively just because a newer version exists.

## Supply chain (npm, Node.js, Python) — strict

Recent npm supply chain attacks make every new or updated package a risk. This project has **no `package.json`, no `requirements.txt` and no Python/Node build step**: the server is Go, and the only npm code is two browser scripts loaded from jsDelivr in `web/index.html` (`marked`, `alpinejs`). A compromised script there runs with the logged-in user's full session (IRC credentials, admin UI, downloads). Keep it that way.

**Pinned sources (the only approved npm code)**
- Pin an exact version in the URL (`pkg@x.y.z`, never `@latest`, `@3`, or a range) **and** an SRI hash: `integrity="sha384-…" crossorigin="anonymous"`. The hash must be computed from the npm tarball file and compared with the bytes jsDelivr serves.
- Only `cdn.jsdelivr.net/npm/` is allowed. No other CDN, no unpkg/esm.sh, no inline `<script>` from third parties.
- Current pins: `marked@18.0.14`, `alpinejs@3.17.6`. Update this line with every bump.
- Do not add a new npm/pip package, CDN script, `npx`/`pipx` call, or `curl | sh` installer without the user's explicit approval. Prefer stdlib, Go, or a few lines of own code.

**Before any bump or new install (all of it, in a fresh empty directory, never in the repo)**
1. Cooldown: the target version must be **≥ 7 days old** (`npm view <pkg> time`). Newer is only allowed for a verified security fix, and then say so.
2. Why: read the release notes and GitHub security advisories. Say whether it fixes a security issue and whether this app is actually exposed (e.g. Alpine's CSP build is not used here).
3. Provenance: `npm view <pkg>@<v> dist.attestations _npmUser` — must be published by GitHub Actions trusted publisher with SLSA provenance. Decode the attestation: repo, workflow, and source commit must match the repo's git tag, and the tarball sha512 must equal the attested subject. A provenance downgrade vs. the previous version is a stop sign.
4. Contents: `npm pack --ignore-scripts`, then diff against the current version: no new files, no `install`/`preinstall`/`postinstall` scripts, no new dependencies, and no new URLs or `fetch`/`XMLHttpRequest`/`sendBeacon`/`WebSocket`/`eval`/`atob` in the bundle we serve.
5. Source diff: read the real code diff between the git tags (`gh api repos/<owner>/<repo>/compare/<old>...<new>`). A vague release note ("security fixes") must be confirmed in code. Check who authored the commits, and whether maintainers or publisher changed.
6. CDN: the bytes from jsDelivr must be identical to the npm tarball file.
7. Only then update the version **and** the SRI hash together, and report the evidence to the user. If any check fails or cannot be done, do not update; tell the user.

**Node.js**
- Not used by the build or runtime. Tooling only (the Claude Code environment); do not add Node to the Makefile, CI, Dockerfile or install scripts.
- Local install: Node 26.15.0 (LTS "Lithium") under `~/.nvm`, default alias; v22.22.2 kept for rollback.
- Get Node only from nodejs.org and verify the GPG signature of `SHASUMS256.txt` (keys from `nodejs/release-keys`, signer fingerprint cross-checked against the Node README) plus the tarball SHA-256. Use an **LTS** line, never a Current/alpha release.
- Never run `npm install`, `npm i`, `npm ci`, or `npx` inside this repo or a downloaded project. If you must inspect a package, use `npm pack --ignore-scripts` / `npm view`, and set `--ignore-scripts` for anything else. Never run lifecycle scripts of an untrusted package.
- Never commit `node_modules`, `package.json`, or lockfiles unless the user decides to introduce a Node build; then a lockfile with integrity hashes, `npm ci --ignore-scripts`, and the same vetting for every transitive dependency are mandatory.

**Python**
- Not used by the app. The only Python is the stdlib-only hook `secret-guard.py` outside this repo. Keep it dependency-free.
- The system `python3` is 3.8.10 (Linux Mint 20 depends on it; do not replace it). A private build lives in `~/.local/python-3.14.10` (built from the python.org source, compared file-by-file with the GitHub tag). It has no sqlite3/bz2/lzma/readline/ctypes modules because the dev headers are not installed, and its `ssl` links the system OpenSSL 1.1.1f (end-of-life), so treat it as tooling only. `python3` on PATH is still the system 3.8.10.
- No `pip install` into the system or user site. If a Python dependency is ever needed: a virtualenv, exact pins with `--require-hashes`, a package that is ≥ 7 days old, vetted like npm packages (typosquatting check, maintainers, sdist/wheel contents, no `setup.py` code execution: prefer wheels with `--only-binary :all:`).
- Run Python that reads untrusted/downloaded files with `python3 -I`, from a different directory than the data.

**Go modules**
- `go.sum` is the pin. New or bumped modules get the same cooldown and review (`go mod download`, `go mod verify`, read the diff). Do not use `replace` directives to unpublished forks.

## Go

- Go runtime is installed at `~/go-install/go` (currently 1.27.5; previous toolchain kept in `~/go-install/go-1.27.1.bak` for rollback). Upgrade only from go.dev with the published SHA-256 checked, and read the release notes first. The system Go at `/usr/bin/go` is 1.13 and must **not** be used.
- **Always build via `make`** — the Makefile points to the correct Go binary automatically:
  - Build: `make build`
  - Test: `make test`
  - Direct invocation: `~/go-install/go/bin/go build -o maxwell-irc .`
- After dependency changes: `~/go-install/go/bin/go mod tidy`

## Server

- The maxwell-irc server runs on port **8085**.
- Do **not** start the server automatically — the user starts it manually (it connects to external IRC servers).
- DB: `./data/xirc.db` (SQLite, per `config.yaml`). Running the binary without `config.yaml` falls back to the default `./data/maxwell-irc.db` — if a stray file of that name appears, something ran without the config.
- Channel message logs: `./data/logs/<serverID>/#channel.log` — useful for validating parse patterns against real traffic.
