# maXwell IRC — User Guide

## Overview {#overview}
maXwell IRC is a self-hosted web client for finding and downloading files that bots offer over IRC XDCC. It connects to IRC servers in the background, and you search, request and manage downloads from the browser — no IRC client needed.

The sidebar is your map: **Search**, **Downloads**, **Files**, **Stats**, **Settings** (admins only) and **Help**. A Simple/Advanced switch at the bottom controls how much detail you see (see [Modes](#modes)).

You log in with an account, or your network may be configured to skip login entirely (see [Access](#access)). Everything you do — searching, requesting downloads, browsing files — works the same either way; only Settings and file-management actions require the admin role.

Good to know: the server binary takes `--config` (path to `config.yaml`), `--debug` (verbose logging) and `--create-admin <name>` (create or reset an admin account, then exit) — these are for the person running the server, not something you'll see in the app. First-time setup and installation are covered in [Installation](#install).

## Concepts: servers, channels, realms {#concepts}
Three things make up how maXwell IRC talks to IRC:

- **Server** — one IRC network connection: host, port, nickname, TLS, auto-connect. Configured under [Settings → Servers](#settings-servers).
- **Realm** — a pairing of two channels on that server: a **chat channel**, where you type a search command and a search bot replies (e.g. `#example-chat`), and a **download channel**, where bots continuously advertise the packs they carry (e.g. `#example-downloads`). Configured under [Settings → Realms](#settings-realms). If you leave the download channel blank, xirc can fill it in automatically the first time it reads that channel's topic on join.
- **Passive index** — bots in a download channel announce their catalog on their own, all the time, whether or not you're searching. maXwell IRC parses every one of those announcements it sees and stores it, building a searchable catalog without ever sending a search itself. That's what **index search** queries: instant, local, and available even if IRC is briefly down.

**Live search** is the other mode: it sends your realm's search command (e.g. `!s some.movie`) to the configured search bot in the chat channel and parses whatever comes back over the next few seconds. It reaches bots or catalogs the passive index hasn't seen yet, but needs a live connection and takes longer.

Both feed the same [Search](#search) view, and both rely on parse patterns — regexes that turn a raw bot line into pack number / filename / size — configured under [Settings → Patterns](#settings-patterns) and, per realm, under [Settings → Realms](#settings-realms).

## Simple and advanced mode {#modes}
The Mode switch at the bottom of the sidebar is a personal display preference, remembered in your browser — it doesn't change any data or permissions.

**Simple** shows only what you need day to day: Search, Downloads, Files and Help. It hides the server/channel tree, the Stats and Settings nav entries, the per-channel side-by-side layout toggle, and the raw IRC user-list panes.

**Advanced** adds everything back: the server tree in the sidebar for jumping straight to a channel, Stats, Settings (if you're an admin), the raw "Bot IRC" console pane per channel, a layout toggle (single pane vs. side-by-side chat/search), and the "All servers" filter on global search.

Switch any time with the Simple/Advanced buttons — nothing is lost either way.

## Search {#search}
Use Search to find files bots are offering, either from the collected [passive index](#concepts) or with a live query.

**How to use it:** pick **Index** or **Live**, type a query, and press Enter or Search. Results show as a table: File, Size, Bot, Pack, First seen, Last seen, Server, Channel, and a Download button. Click a column header to sort. Save a query with **Bookmark** and reuse it from the "Saved searches…" dropdown.

Live search targets the realm's configured search bot; if none is set, it auto-detects from the first reply. A search stops waiting after the realm's search timeout.

Good to know: a row is only downloadable once xirc knows the bot nick and pack number — some raw or unparsed lines aren't. Admins see a "teach parser" link on unparsed rows to add a matching pattern on the spot (see [Settings → Patterns](#settings-patterns)). Requesting a pack queues it under [Downloads](#downloads); whether the file is actually kept or only counted is controlled by the "Download mode" toggle on the [Stats](#stats) page.

**Sharing:** tick rows (or the header box for all) and press **Copy links (N)**, or use 🔗 on a single row. You get one `xirc://` link per pack — paste them anywhere; another xirc adds them with **Add links**. On plain `http://` the browser blocks clipboard access, so a box with the links pre-selected opens instead. **First seen / Last seen** show when the index first and most recently saw a pack; live search-bot rows show when they arrived.

## Downloads {#downloads}
The Downloads view lists every pack you've requested and its progress.

Status moves through: **queued** → **downloading** → **processing** (file received, being moved/extracted) → **completed**, or **failed** if something went wrong. **needs_action** means a bot sent a file xirc wasn't expecting (no matching pending request) — retry it once it's fixed, or ignore it. **file exists** means the download is complete but a file of that name is already in the destination folder; it waits, without taking a download slot, until someone decides.

**When a file already exists:** by default xirc asks. The dialog shows the full path of the file that is there. **Keep both** stores the new file under another name, such as `name (1).ext`. **Overwrite** deletes the existing file and puts the new one in its place. Tick **Always do this (changes the setting)** to stop being asked; files that are already waiting are still asked about one by one. Only admins can overwrite or change the setting; other users can choose **Keep both**. The dialog opens by itself when a download finishes, unless another window is open or you are typing. Close it (× or Esc) to decide later: it then stays closed until you click **Decide…** on a row. **Cancel** on a waiting row deletes the new file and keeps the existing one. Change the behaviour under [Settings → System](#settings-system): **Ask me**, **Keep both** or **Overwrite**. If the file still cannot be moved after your answer (no space, no permission), the row keeps waiting and the dialog shows the reason instead, with **Try again**. Such a row reads **not moved**, and **Cancel** there simply deletes the downloaded file. Files unpacked from an archive never ask; they get a name such as `name (1).ext`.

**How to use it:** **Status** asks the bot for your place in its queue (`XDCC QUEUE`); the bot's latest reply to a waiting download — queue position, "Sending you pack", or a refusal — shows under the filename. Cancel a queued or downloading item (xirc also tells the bot: `XDCC REMOVE` while queued, `XDCC CANCEL` once the bot has offered the file); Retry a failed, cancelled or needs_action one. Admins can also reorder the queue with "Move to front", pick a specific destination folder before it starts (instead of the automatic one — see [Routing](#routing)), and toggle per-download auto-extract for archives. Click the folder icon to jump to a download's location in [Files](#files).

**Resume:** an interrupted download keeps what it has (a `.part` file in the temporary folder). The next try asks the bot to continue from there (`DCC RESUME`), going back 64 KiB to check that the data still matches. It starts over if the bot does not answer within 20 seconds, if the offered name or size changed, or if less than 64 KiB had arrived. If the data does not match, the partial file is deleted and the download fails; the next retry starts at the beginning. Retry resumes a failed download, and downloads stopped by a restart resume by themselves. **Cancel**, deleting a download and deleting its server remove the partial file.

**Passive DCC:** normally a bot listens and xirc connects to it, which works behind any router. Some bots (firewalled ones) instead offer *passive* (reverse) DCC: xirc must listen and the bot connects in. Enable it in [Settings → System](#settings-system): enter a TCP port range (e.g. `50000-50010`, one port per simultaneous passive transfer), forward that range on your router to this machine (with Docker, also publish it in `docker-compose.yaml`), and optionally the router's public IPv4 or your DynDNS hostname (empty = auto-detect via public IP services, then OpenDNS). Without a range such downloads show **needs_action**. If the bot doesn't connect within two minutes the download fails with a "port forwarded?" hint.

Good to know: once a pack is requested, xirc waits up to one hour for the bot to actually send it before giving up and marking it failed.

**Add links** (Search toolbar): paste `xirc://` links from another xirc or anywhere else and press **Check** — each link shows its network, pack, file, first/last seen and a status (*ok*, *unknown network*, *already queued*, *already downloaded*, *duplicate in paste*). Untick what you don't want and **Queue selected**. Links are matched to your servers by host, so the network must be configured here. **Direct download** in the same dialog queues packs by realm, bot and pack number (`5`, `5,7,9` or `5-8`, up to 50); without a filename the download shows the pack until the bot sends it. **Paste /msg command** takes the commands channels post, like `/msg SomeBot xdcc send #12` (one per line), for the realm picked under Direct download. Scripts on a trusted network can queue links too — the API only accepts JSON: `curl -H 'Content-Type: application/json' -d '{"text":"xirc://…"}' http://<host>:8085/api/links/queue`.

## Routing, library and auto-extract {#routing}
After a download finishes, maXwell IRC can sort it automatically instead of leaving it flat in the downloads folder. This is the **library**: a set of categories (series, show, movie, music, magazine, ebook, game, software), each matching by file extension and filename pattern, in priority order. A matched file is moved under the category's folder, with the destination path built from a template like `{title}/{season_dir}`. A file that matches nothing stays where it landed.

Archives (tar/zip/rar/7z) inside a matched category can be auto-extracted: the archive is unpacked and its contents flattened into the resolved folder, and — if the category and the individual download both allow it — the archive is deleted afterward, only once extraction succeeded. Series, movie and music categories extract (and delete the archive) by default; others don't.

Configure categories, the media root and auto-organize under [Settings → Library](#settings-library); the same mechanics drive the manual **Extract…** action in [Files](#files).

## Files {#files}
Files is a browser for everything under your configured destination folders (downloads, media, and any subfolders).

**How to use it:** pick a Destination on the left, browse or filter, click a file to open it. Playback is native-only, so video (mp4, m4v, webm, mkv, mov), audio (mp3, m4a, aac, flac, ogg, opus, wav), PDF, and images (jpg, jpeg, png, gif, webp, avif) open in a built-in viewer; text files (subtitles, .nfo, .txt and anything else that turns out to be text) open in a text window; other files download instead. Even within a playable extension, your browser may not decode the codec inside it — an MKV using HEVC, AC3 or DTS, for example, usually needs downloading and playing in a desktop player like VLC; the viewer shows a "can't play" message when that happens. Every file also has a ⬇ download button regardless of whether it can preview.

**Admin-only:** drag-and-drop or "Move to…" between destinations, rename, delete (folders go with their contents), create folders, and create empty files (**+ New file** — the new file opens straight in the text editor). **Extract…** appears next to the first volume of a detected archive; it runs in the background and unpacks into a new folder named after the archive. "Delete archive afterwards" removes all volumes of the archive, but only if extraction succeeded — failures are left in place and show up in the error list next to the file.

**Text files:** admins can edit files up to 2 MB and save with the Save button or Ctrl+S; everyone else sees them read-only. Larger files (logs) open read-only in 256 KB pieces with "Load more" and "Jump to end". The encoding is detected (UTF-8, otherwise CP437 for .nfo/.diz and Windows-1252 for the rest) and can be switched in the window; saving keeps the file's encoding (or the one you switched to in the window) and normalises line endings to the file's dominant style (lone CR and `\r\r\n` become that style), and refuses characters the encoding can't store instead of mangling them. If the file changed on disk since you opened it, you're asked whether to overwrite it or keep editing. Binary files are recognized by content and simply download.

## Statistics {#stats}
Stats summarizes your download history and how full the passive index is.

Summary cards: total transfers, success rate, total bytes transferred, and bytes actually kept on disk. Below that, a paged history of individual downloads, and two index tables — one per download channel (bots seen, files, advertised bytes, last activity) and one per bot (adds transfer count and average/peak speed, from completed downloads).

The **Download mode** toggle here — "Save file" vs. "Stats only (don't save)" — is what search's Download button uses when you request a pack: in stats-only mode, xirc still transfers the file to confirm the bot has it and records size/speed, but deletes it immediately instead of keeping it. Useful for building up the index or checking a bot's health without spending disk space.

## Settings: Servers {#settings-servers}
The IRC networks maXwell IRC connects to (admin-only).

**How to use it:** Add Server with a name, host, port, nickname, SSL, auto-connect and authentication (none, NickServ or SASL, with a password); Edit or Delete existing ones from the table. With SSL on, **Verify certificate** refuses a server whose certificate cannot be checked: it is on for new servers and off for servers from before the setting, so turn it off only for a self-signed certificate you trust. When editing, leave the password empty to keep the current one; **Show** reveals the stored password and switching authentication to None removes it. The password is stored in clear text, because maXwell has to send it to NickServ/SASL on every connect, so use **Generate** for a random one rather than a password you use elsewhere. **Register nick with NickServ** (edit only, server must be connected) sends `REGISTER <password> <email>` for the server's nickname and saves the password; NickServ's reply appears in the NickServ chat tab. Channels that only admit registered nicks show a "needs a registered nick" line in their chat tab until the nick is identified.

A server needs at least one realm before it's useful for searching or downloading — see [Settings → Realms](#settings-realms).

**Quick add** (➕ above Overview in the sidebar): paste a link like `irc://irc.example.net/#channel` (`ircs://` for TLS, `:port` optional, several channels comma-separated). It also takes a `/msg SomeBot xdcc send #12` command and asks which realm the bot is in. An unknown network is added as a new server (you pick the nickname) and connected; each channel becomes a realm and is joined.

## Settings: Realms {#settings-realms}
The chat/download channel pairs for each server (see [Concepts](#concepts) for what a realm is).

**How to use it:** pick a server, then Add Realm: the chat channel name (e.g. `#example-chat`), a display name, a channel key if the channel is `+k`, the search command (e.g. `!s`), the download channel (e.g. `#example-downloads`), the search bot (leave blank to auto-detect on the first search), a search timeout, and whether to auto-join it on connect. From the same form you can scope existing parse patterns to just this realm.

**Forget index entries after** (per realm, default 30 days): packs the realm's bots haven't advertised for that long are removed from the index by the index-expiry job — scheduled under [Settings → System](#settings-system) (default daily at 04:00). 0 keeps the realm's entries forever. Independently, when a bot sends a different file than the index promised for a pack, the old entry is replaced right away.

**Transfer encryption** (per realm): by default xirc requests packs with `xdcc ssend`, so bots that support SSL transfers send over SSL; a bot that answers with a plain offer, says it doesn't know the command, or doesn't answer within a few seconds gets a normal `xdcc send` instead. **SSL only** never accepts an unencrypted transfer — the download fails with the reason; **Plain DCC only** never asks for SSL. Bot certificates are self-signed and aren't checked, so SSL hides transfers from eavesdroppers (ISP, shared networks) but not from an active attacker. Works with passive DCC too. Downloads that ran over SSL show 🔒 in the Downloads list. Each bot's answer is remembered permanently, so later requests go straight to `xdcc ssend` or `xdcc send`; the "no answer" fallback waits about 8 seconds, once per bot.

Good to know: leaving the download channel blank isn't final — xirc fills it in the first time it reads that channel's topic after joining, if the topic names one.

## Channel discovery {#discovery}
Finds channels on a network that look like XDCC channels (admin-only).

**How to use it:** open a server (click its name in the sidebar) and press **Scan now** in the Discovered channels card. maXwell lists the network's channels and keeps those whose name or topic contains `xdcc`, `dcc`, `download` or one of your extra keywords (Settings → System → Channel discovery). **Preview** joins the channel (and its partner) and opens it, with a bar on top to mark it as the chat or download channel (preset from detection), set the partner, and **Save as realm** — or **Leave** to part again. **Add as realm** opens a prefilled realm form; **Dismiss** hides a channel for good. The Overview entry in the sidebar shows a badge for new finds. Each server has a discovery mode and an optional **Scan on connect** (Settings → Servers). **Normal** mode joins each keyword match briefly to read its topic and join notices (a partner channel such as `#example-chat`), and leaves once the join burst is over (or after the normal stay time, if set). **Aggressive** joins the 500 busiest channels on the network, keyword or not, up to 20 at a time, and stays in each for the configured time to count bot ads, so a scan can run for hours (about channels ÷ 20 × stay time; 500 channels at 30 minutes ≈ 12.5 hours). Network operators may treat this as spam, and it can get you throttled or banned. Channels you already joined or that belong to a realm are never parted.

## Settings: Library {#settings-library}
Where finished downloads are organized (see [Routing](#routing) for the mechanics).

**How to use it:** toggle auto-organize, set how many folder levels deep to search, and the media root, all globally. Per category (Series, Show, Movies, Music, …): enable/disable it, its folder, path template (with the fields it accepts shown below the input), season-folder style for series, create-folders / auto-extract / delete-archive-after-extract, and — under Advanced — its file extensions, regex patterns, and priority (higher wins on a tie). "Re-detect from folders" reseeds categories from what's already on disk; the preview box below tests a filename against the current rules before you save.

## Settings: Patterns {#settings-patterns}
The regexes that turn a raw bot line into a pack number, filename and size (see [Concepts](#concepts)).

**How to use it:** the table lists every pattern with its scope (global or one realm/channel), regex, priority and tags — click a row's scope or tags to edit them inline. Export the whole set as YAML or JSON, or Import a file to add more. Paste a raw IRC line into the tester at the bottom to see which pattern matches and what fields it extracts.

Good to know: an unparsed row in [Search](#search) has a "teach parser" link for admins that opens a trainer to build a new pattern from that exact line.

## Settings: General {#settings-general}
Personal display preferences — stored only in your browser, not shared with other users.

**How to use it:** pick a date format from the presets (DD-MM-YYYY, YYYY-MM-DD, MM/DD/YYYY, each with time) or type your own; the preview below updates live.

**Debug mode** (Show bot traffic): lists each realm's bots — the ones you requested packs from, plus its search bot — under the realm in the sidebar (advanced mode). Click one to open a panel over the bot chat with every message to and from that bot: your `xdcc send` requests and passive-DCC replies (→) and the bot's notices, messages and DCC offers (←). When the server refuses to deliver a message to the bot (for example "You must be connected via TLS to message this user"), that shows in red, and a download waiting on the bot fails right away with the server's reason. Close it with × or Esc. The buffer holds messages since the last restart.

## Settings: Users {#settings-users}
Accounts and roles (admin-only tab). See [Access](#access) for what each role can actually do.

**How to use it:** the table lists every user with their role; change a role from the dropdown, Reset password, or Delete a user (you can't delete yourself). Add a new one at the bottom with a username, a password (minimum 8 characters), and a role.

## Settings: System {#settings-system}
Server-wide configuration (admin-only), applied live when you Save.

**How to use it:** Storage (downloads/temp folder, minimum free space), Downloads (max parallel transfers, filename mismatch, files that already exist, passive DCC ports and public IP — see [Downloads](#downloads)), Maintenance (how long to keep search results and the index size cap, plus two schedules — search results & index size, and index expiry — each with a start time and "run every N hours": with a start time a job runs then and every N hours until the next day's start, e.g. 04:00 every 6 h → 04, 10, 16, 22; without one it counts from server start), Login (trusted networks/role/proxies/allowed host names — see [Access](#access)), and Interface — **Help blocks start**, which controls the collapsible help panel (the same text you're reading now) under each view: always open, open once per browser until you close it, or closed until you click the ⓘ icon. A read-only Server card shows host, database and config-file location for reference.

Good to know: any field can be locked by an environment variable on the server — locked fields show disabled with a tooltip naming the variable. If the config file itself can't be written, Save is disabled and a warning explains why.

## Settings: Backup {#settings-backup}
Export servers and realms (with all their channels) and system settings to a JSON file, and import such a file here or on another xirc (admin-only).

**How to use it:** under Export, tick whole servers, single realms (their server comes along, holding only those realms) or "All", optionally System settings, then Export. Under Import, pick a file: a preview lists every item as *new*, *exists* (with the fields that would change) or *error*. Choose whether existing items are skipped or overwritten, override that per row (or exclude a row), then Apply — the result column shows what happened to each item.

Good to know: passwords and channel keys are never exported, and an import never changes the ones already set — re-enter them after importing onto a new machine. Login/access settings (trusted networks, role, proxies, allowed host names) are never exported or imported. Import only adds or updates; nothing missing from the file is deleted. Settings fixed by an environment variable keep their current value.

**Search index:** **Export index** downloads the index (for the servers ticked above) as a gzip file with one `xirc://` link per file. **Import index** merges such a file into this instance's index, keeping each file's first and last seen dates; where the file and the local index disagree about a pack, the more recently seen entry wins. Files are matched to servers by host — import the config first on a new machine. The index cap from System settings is applied afterwards.

## Access: login, roles, trusted networks {#access}
Every account has a role: **admin** (Settings, all file-management actions, pattern edits, user management) or **user** (search, request downloads, browse and view files, read-only elsewhere). Anonymous visitors, before logging in, can still reach the login page and the app's static assets — every API action requires a session or a trusted network.

You can also skip login by IP: networks listed under [Settings → System](#settings-system) (or set at install time) are granted a configured role — admin or user — without a password, useful for a trusted home LAN. Behind a reverse proxy, only proxies you've explicitly trusted are allowed to report a client's real IP or HTTPS state via forwarding headers; anyone else's headers are ignored.

Skipping the login only works when you open xirc by IP address or a local name (a name without a dot, or one ending in `.localhost`, `.local`, `.lan`, `.internal` or `.home.arpa`). If you use another name, such as a domain, add it under [Settings → System](#settings-system) → **Host names that may skip login** (`auth.allowed_hosts`). Logging in with a password works under every name.

Login attempts are rate-limited per IP: after 5 failed attempts within a minute, further attempts are refused for the rest of that minute.

## Installation {#install}
Run `sudo scripts/install.sh` on the target machine and choose **native** (installs a systemd service directly) or **docker** (writes a `docker-compose.yaml` + `.env` and runs it via Docker Compose). Either way it asks for your downloads/media paths and the port to listen on.

For the database, native mode offers **sqlite** or an **existing MariaDB/MySQL** server you already run. Docker mode offers the same two plus a third: **bundled** — a MariaDB container the wizard sets up and manages alongside xirc, with generated passwords.

Full walkthrough, including remote deploy and reverse-proxy options: [install.md](https://github.com/RealDtx/maxwell-xirc/blob/master/docs/install.md).
