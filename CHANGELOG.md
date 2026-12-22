# Changelog

Notable changes per release. Older releases: see the GitHub release pages.

## [v0.15.1-beta] - 2026-12-22

### Fixed
- **MySQL 8:** xirc now starts on MySQL 8; creating the tables used to fail with "BLOB, TEXT, GEOMETRY or JSON column 'tags' can't have a default value". MariaDB was not affected.
- **MySQL 8:** loading the sample lines that no parse pattern matched no longer fails.

## [v0.15.0-beta] - 2026-12-22

### Added
- **Ask before overwriting:** when a finished download's name is already taken, xirc asks whether to overwrite or keep both (setting `downloads.on_conflict`: `ask`, `keep_both`, `overwrite`; only admins can overwrite).
- **Resume interrupted downloads:** a download that breaks off keeps its partial file. Retry, or a restart of xirc, asks the bot to continue from there (`DCC RESUME`). If the bot does not answer, the download starts over; if its data does not match the partial file, that file is deleted and the download fails, so the next Retry starts at the beginning. **Cancel** and deleting a download (or its server) delete the partial file.

### Changed
- **Bounded message buffers:** xirc keeps at most 2000 message buffers in memory and at most 64 log files open at once. The least recently active buffers are dropped from memory; their log files stay on disk.

### Fixed
- A download whose transfer is truncated or stops making progress is marked failed instead of completed.
- A finished download never replaces an existing file unless you chose **Overwrite**; an existing file also survives a move that fails halfway.
- Cancel and Retry pressed close together no longer leave a download in the wrong state, and a cancel made while a bot's offer is being answered sticks.
- Downloads that fail early (for example an unencrypted offer on an SSL-only network, or too little space in the temporary folder) show the reason instead of hanging.
- A zip archive larger than the free space is refused instead of filling the disk.
- Reconnecting works after the server closes the connection, and dead connections are detected after a timeout.
- Saving a server while it waits to retry keeps it reconnecting.
- Typing `/quit` keeps a server disconnected instead of reconnecting after a moment.
- **Connect** works at once while a server waits for its next attempt, and the page shows "retrying" for it instead of "disconnected".
- `/nick` with a name that is taken no longer renames you to `yourname_`, and xirc follows changes of its own nick.
- **Disconnect** stops a connection attempt at once, and a server that stops responding no longer blocks the actions for other servers.
- A passive download that starts just as xirc is stopped continues after the restart instead of being marked failed.
- After a crash while copying to another drive, the next attempt reuses the hidden partial copy instead of leaving another one behind.
- Deleting a server disconnects it and removes it from the status list at once.
- Downloads queued in the same second start in the order they were added; on MariaDB/MySQL the last one used to start first.
- Login to servers that send the SASL challenge without a colon no longer hangs, and a server that refuses SASL fails the login at once.
- Invalid parse-pattern regexes are rejected when saved, instead of failing later.
- Warnings from the download engine (such as a failed extraction) appear in the UI, and the UI refreshes after its connection to xirc was interrupted.
- Stopping xirc waits for its components but never hangs on exit.
- Deleting a `needs_action` download works, and the stats-only flag of a download is saved.

### Security
- **Admin-only events stay with admins:** other users no longer receive them over the WebSocket, and open WebSocket connections close when a user's access ends.
- **Channel logs** are readable only by the user xirc runs as and its group; an existing log folder is tightened at the next start.
- **Service passwords are masked** in logs and buffers, and only admins can send messages to network services such as NickServ.
- **Request bodies are size-limited** and responses carry basic security headers.
- **Offered file names** from bots are reduced to one safe file name before they touch the disk.
- **Release checksums** are published with each release and verified by the installer.
- **Behaviour change: IRC server certificates can now be verified, per server.** New servers have **Verify certificate** on when SSL is used; an unverifiable certificate is refused and the error says which setting to change. Servers that already exist keep connecting unverified until you turn it on. DCC transfers over SSL stay unverified (bots have no verifiable certificates).
- **Behaviour change: network login needs a local host name.** Clients on a trusted network (and the Docker host's browser) now skip the login only when xirc is opened by IP address or a local name (a name without a dot, `*.localhost`, `*.local`, `*.lan`, `*.internal`, `*.home.arpa`). Before, any website could point its own name at xirc and act as the trusted client (DNS rebinding). **If you use network login under a domain name, add that name** to the new setting `auth.allowed_hosts` (Settings → System, or `XIRC_AUTH_ALLOWED_HOSTS`). Login with a password works under every name.

## [v0.14.1-beta] - 2026-12-14

### Security
- **Alpine.js 3.17.5 → 3.17.6** (web UI): upstream fixes for attribute-value injection in `x-bind` objects and a hardened CSP expression evaluator. The UI does not use the CSP build, so no known exposure, but the update is recommended upstream.
- **Subresource Integrity** for the two scripts the UI loads from jsDelivr (`marked`, `alpinejs`): the browser now refuses them if the served bytes ever differ from the pinned, verified files.

### Changed
- Built with Go 1.27.5, which includes upstream security fixes for `net/http`, `encoding/json` and `mime/multipart`.

## [v0.14.0-beta] - 2026-11-29

### Added
- **Folder sizes** in the file manager: each folder shows the total size of everything inside it next to its item count, and sorting by size now sorts folders too.
- **Disk usage breakdown**: click the disk bar in the sidebar for a pie chart and table of what takes up the space in a folder — the 7 largest entries plus "Other". Click a folder to drill in, ".. (up)" to go back; a dropdown switches between destination roots.
- **Native install with MariaDB in a container**: `scripts/install.sh` → native → database `docker` starts MariaDB (`deploy/mariadb-compose.yaml`, localhost only, generated passwords) and points xirc at it. All combinations are now covered: native or Docker xirc, each with SQLite, a MariaDB container, or your own MariaDB/MySQL.

### Changed
- **Docker: bundled MariaDB is the default** — `deploy/.env.example` and the installer (`scripts/install.sh` → docker) now start the `mariadb` profile; SQLite stays available (`COMPOSE_PROFILES=`, `DB_DRIVER=sqlite`). Existing installs keep their database: the compose file's fallbacks are unchanged and an existing `.env` is reused as is.
- **MariaDB/MySQL at startup**: xirc waits up to 2 minutes for the database to accept connections (logged once) instead of exiting and being restarted — e.g. when its MariaDB container is still starting at boot. A wrong password or database name still fails at once.

## [v0.13.3-beta] - 2026-11-04

### Fixed
- SQLITE_BUSY on login and when queuing downloads, still seen on slow disks (Docker Desktop on Windows) despite the 5 s wait: xirc now uses a single SQLite connection, so its own database calls queue up in order instead of racing each other inside SQLite.

## [v0.13.2-beta] - 2026-11-03

### Fixed
- Queuing a download or clearing the download list failed silently; the error is now shown.

### Added
- Startup warning when SQLite can't use WAL mode (`sqlite: WARNING: WAL mode unavailable`), typically because `./data` is a Docker Desktop folder shared from Windows or macOS — every write then fails with "database is locked". The install guide now says to keep the install directory inside WSL there.

## [v0.13.1-beta] - 2026-11-03

### Fixed
- "database is locked (5) (SQLITE_BUSY)" on login, when clearing downloads and on other writes while bots are advertising or downloads are running: SQLite writers now wait up to 5 s for each other instead of failing at once, and transactions take the write lock up front.

## [v0.13.0-beta] - 2026-11-03

### Added
- **SSL transfers**: packs are requested with `xdcc ssend`, so bots that support it (DCC SSEND) send over TLS — active and passive. Per realm (Settings → Realms → Transfer encryption): *SSL, fall back to plain* (default: plain offer, "unknown command" or no answer within ~8 s → normal `xdcc send`), *SSL only*, or *Plain DCC only*. Each bot's SSL support is remembered in the database (also learnt from "ssl supported" notices), so the fallback wait happens at most once per bot. SSL downloads show 🔒. Bot certificates are self-signed and not verified.
- **Index expiry**: each realm has *Forget index entries after N days* (default 30, 0 = never); packs its bots haven't re-advertised for that long are removed from the index (default daily at 04:00).
- **Maintenance schedules**: both jobs — search results & index size, and index expiry — take a start time and "run every N hours" (Settings → System; `maintenance.start_time` / `interval_hours`, `index_expiry_start_time` / `index_expiry_interval_hours`).

### Changed
- Replacing a pack's index entry when a bot sends a different file now matches the bot's nick case-insensitively.
- Updating a realm through the API keeps fields the request leaves out instead of resetting them.

## [v0.12.0-beta] - 2026-11-03

### Added
- **Channel discovery** (admin): finds XDCC channels on a network. *Normal* mode lists channels and keeps those whose name or topic matches `xdcc`, `dcc`, `download` or your own keywords, pairing chat and download channels. *Aggressive* mode joins the busiest channels and counts bot ads (asks for confirmation; operators may treat it as spam). Scan now, or on connect per server; results in the server view, with a badge and notice on the Overview.
- **Preview a discovered channel**: joins it (and its partner) and opens it, with a bar to mark it as chat or download channel (preset from detection) and save it as a realm, or leave again. The discovered-channels table sorts by any column, most users first.
- **Passive (reverse) DCC** for bots that connect to you instead: set a port range under Settings → System, forward it on your router (and publish it in Docker). The address sent to bots is your public IPv4 or a **DynDNS hostname**; left empty, it is detected via public IP services, then OpenDNS.
- **Quick add** (➕ above Overview): paste `irc://irc.example.net/#channel` (`ircs://` for TLS) to add the server and its channels as realms, or a `/msg SomeBot xdcc send #12` command to queue a pack (asks for the realm).
- **Add links** takes `/msg <bot> xdcc send #N` commands too; the button is now a primary **＋ Add links**.
- **Bot debug mode** (Settings → General → Show bot traffic): each realm's bots are listed under it in the sidebar; click one for a panel with every message to and from that bot.
- **Downloads → Status**: asks the bot for your queue position (`XDCC QUEUE`); the bot's latest reply shows under the filename.
- **Retry** for cancelled downloads.

### Changed
- **Cancel tells the bot**: `XDCC REMOVE` while queued, `XDCC CANCEL` once the bot has offered the file (before, a re-request was answered with "You already requested that pack" until the bot's 180 s timeout).
- When the server refuses to deliver a message to a bot (e.g. "You must be connected via TLS to message this user", "No such nick"), the download fails at once with that reason instead of after an hour, and the refusal shows in red in the bot's debug panel.
- Ticking TLS in the server form moves a default port 6667 to 6697 (and back); a "not a TLS handshake" connect error explains the port mix-up.

### Fixed
- A new or deleted server (or deleted realm) showed in the sidebar only after a page reload.
- A DCC transfer whose connection failed hung in "downloading" instead of failing.
- Retried downloads waited for the next one-minute sweep before starting.
- README claimed passive mode needs no port forwarding — it does.

## [v0.11.0-beta] - 2026-11-01

### Added
- Downloads whose offered filename differs from the pack list (outdated list, swapped pack) are flagged with ⚠ mismatch; `downloads.on_mismatch` decides whether such files are skipped (default) or downloaded unsorted.
