function escHtml(s) {
    return s.replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;');
}

// --- File manager icons ---

const FM_ICON_CATEGORIES = {
    video: ['mkv', 'mp4', 'avi', 'mov', 'wmv', 'webm', 'm4v', 'ts'],
    audio: ['mp3', 'flac', 'm4a', 'ogg', 'opus', 'wav', 'aac'],
    subtitle: ['srt', 'sub', 'ass', 'ssa', 'txt', 'nfo'],
    book: ['pdf', 'epub', 'mobi', 'azw3', 'cbz', 'cbr'],
    archive: ['zip', 'rar', '7z', 'tar', 'gz', 'tgz', 'bz2', 'xz', 'zst'],
    disc: ['iso', 'img'],
    image: ['jpg', 'jpeg', 'png', 'gif', 'webp', 'avif'],
    app: ['exe', 'msi', 'dmg', 'pkg', 'deb', 'rpm', 'appimage'],
};

const FM_ICON_SVG = {
    folder: '<path d="M2 4a1 1 0 0 1 1-1h3.3l1.4 1.5H13a1 1 0 0 1 1 1V12a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1V4z"/>',
    video: '<rect x="2" y="3" width="12" height="10" rx="1"/><path d="M2 6h12M2 10h12M5.5 3v3M5.5 10v3M10.5 3v3M10.5 10v3"/>',
    audio: '<circle cx="5" cy="12" r="1.6"/><circle cx="12" cy="10.5" r="1.6"/><path d="M6.6 12V4l7-1.3v7.3"/>',
    subtitle: '<path d="M4 2h6l3 3v9a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V3a1 1 0 0 1 1-1z"/><path d="M10 2v3h3"/><path d="M5 9h6M5 11.5h4"/>',
    book: '<path d="M3 3.4C3 2.6 3.7 2 4.5 2H8v11H4.5C3.7 13 3 13.6 3 14.4V3.4z"/><path d="M13 3.4c0-.8-.7-1.4-1.5-1.4H8v11h3.5c.8 0 1.5.6 1.5 1.4V3.4z"/>',
    archive: '<rect x="2.5" y="3" width="11" height="10" rx="1"/><path d="M8 3v1.4M8 6v1.2M8 8.6v1.2M8 11.2v1.8"/>',
    disc: '<circle cx="8" cy="8" r="6"/><circle cx="8" cy="8" r="1.4"/>',
    image: '<rect x="2" y="3" width="12" height="10" rx="1"/><circle cx="6" cy="6.5" r="1.2"/><path d="M2 11l3.5-3.5L8 10l2.5-2.5L14 11"/>',
    app: '<rect x="2.5" y="2.5" width="11" height="11" rx="2.5"/><path d="M6.5 5.5l4 2.5-4 2.5z"/>',
    generic: '<path d="M4 2h5l4 4v8a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V3a1 1 0 0 1 1-1z"/><path d="M9 2v4h4"/>',
};

function fmExt(name) {
    var i = (name || '').lastIndexOf('.');
    return i > 0 ? name.slice(i + 1).toLowerCase() : '';
}

function fmCategory(entry) {
    if (entry.is_dir) return 'folder';
    var ext = fmExt(entry.name);
    for (var cat in FM_ICON_CATEGORIES) {
        if (FM_ICON_CATEGORIES[cat].indexOf(ext) !== -1) return cat;
    }
    return 'generic';
}

const FM_VIEWABLE = {
    video: ['mp4', 'm4v', 'webm', 'mkv', 'mov'],
    audio: ['mp3', 'm4a', 'aac', 'flac', 'ogg', 'opus', 'wav'],
    pdf: ['pdf'],
    image: ['jpg', 'jpeg', 'png', 'gif', 'webp', 'avif'],
};

// Icon categories that are never text: a click downloads directly instead
// of probing /api/files/text. Everything else (subtitle, generic) tries text.
const FM_BINARY_CATEGORIES = ['video', 'audio', 'book', 'archive', 'disc', 'image', 'app'];

// fmViewKind returns 'video'|'audio'|'pdf'|'image' or '' (download instead).
function fmViewKind(name) {
    var ext = fmExt(name);
    for (var k in FM_VIEWABLE) {
        if (FM_VIEWABLE[k].indexOf(ext) !== -1) return k;
    }
    return '';
}

// Mirrors library.ArchiveVolumes' "first volume" rule for showing Extract.
function fmIsFirstArchiveVolume(name) {
    var n = (name || '').toLowerCase();
    var m = n.match(/\.part(\d+)\.rar$/);
    if (m) return parseInt(m[1], 10) === 1;
    if (/\.7z\.\d{3}$/.test(n)) return /\.7z\.001$/.test(n);
    return /\.(zip|rar|7z|tar|tar\.gz|tgz|tar\.bz2|tbz2|tar\.xz|txz|tar\.zst)$/.test(n);
}

function fileIcon(entry) {
    var cat = fmCategory(entry);
    var svg = FM_ICON_SVG[cat] || FM_ICON_SVG.generic;
    return '<svg class="fm-icon fm-icon-' + cat + '" width="16" height="16" viewBox="0 0 16 16" ' +
        'fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round">' +
        svg + '</svg>';
}

function getCharOffset(container, node, offset) {
    // Walk text nodes in container up to (node, offset), summing lengths
    const walker = document.createTreeWalker(container, NodeFilter.SHOW_TEXT);
    let count = 0;
    let current;
    while ((current = walker.nextNode())) {
        if (current === node) {
            count += offset;
            break;
        }
        count += current.textContent.length;
    }
    return count;
}

document.addEventListener('alpine:init', () => {
    Alpine.data('appStore', () => ({
        servers: [],
        ircStatus: {},
        activeView: 'channel',
        activeServer: null,
        activeChannel: null,
        expandedServers: {},
        searchQuery: '',
        realmSearchQuery: '',
        searchResults: [],
        _searchSel: {},         // searchRowKey -> row, for "Copy links"
        linksCopyText: null,    // fallback textarea when the clipboard API is unavailable
        addLinks: { open: false, text: '', rows: null, errors: [], sel: {}, busy: false, result: '', error: '',
                    realmId: '', bot: '', packs: '', name: '', msg: '' },
        patternTrainer: {
            open: false,
            rawLine: '',
            annotations: [],
            fieldPickerVisible: false,
            fieldPickerX: 0,
            fieldPickerY: 0,
            pendingStart: null,
            pendingEnd: null,
            patternName: '',
            previewRegex: '',
            saving: false,
            savedCount: null,
            error: '',
        },
        _trainerFields: [
            { field: 'filename',        label: 'Filename',      color: '#4a9eff' },
            { field: 'pack_number',     label: 'Pack #',        color: '#f59e0b' },
            { field: 'filesize',        label: 'File Size',     color: '#10b981' },
            { field: 'bot_nick',        label: 'Bot Nick',      color: '#8b5cf6' },
            { field: 'downloads_count', label: 'Downloads',     color: '#ef4444' },
            { field: 'skip_number',     label: 'Skip (number)', color: '#6b7280' },
            { field: 'skip',            label: 'Skip (text)',   color: '#6b7280' },
        ],
        searchRunning: false,
        savedSearches: [],
        searchSort: { col: 'pack_number', dir: 'asc' },
        searchToken: 0,
        _searchSince: null,
        _searchDisplayLimit: 200,
        searchBotWarning: null,
        searchTargets: [],
        searchViewMode: localStorage.getItem('mxirc_searchViewMode') || 'merged',
        downloads: [],
        downloadFilter: 'all',
        downloadSearch: '',
        dlSort: { col: 'created_at', dir: 'desc' },
        downloadTargets: [],
        _dlTargetsLoaded: false,
        _dlPredicted: {},       // filename -> predicted path, relative to media root (from /library/preview)
        _dlPredictedFull: {},   // filename -> predicted destination folder (absolute)
        _dlMediaRoot: '',
        _dlMediaRootLoaded: false,
        ircMessages: {},
        _msgVersion: 0,  // bumped whenever ircMessages or serverMessages change; forces x-for re-eval
        ircInput: '',
        showIrcConsole: false,
        ws: null,
        wsRetryTimer: null,

        // Settings state
        settingsTab: 'servers',
        settingsServers: [],
        settingsChannels: [],
        settingsServerId: null,
        serverForm: { id: null, name: '', host: '', port: 6667, nickname: '', ssl: false, tls_verify: true, auto_connect: false, enabled: true, discovery_mode: 'normal', discovery_on_connect: false },
        authPwVisible: false,
        nickReg: { open: false, email: '', busy: false, msg: '', ok: false },
        channelForm: { id: null, server_id: null, name: '', search_command: '', download_channel: '', search_bot: '', search_timeout: 10, auto_join: false, enabled: true },
        showServerForm: false,
        showChannelForm: false,

        // Library (auto-organize) settings
        library: null,          // {auto_organize, search_depth, media_root, categories:[]}
        libraryKinds: {},       // {kind: [fieldName]}
        _libraryOriginal: null, // JSON snapshot for Reload
        libraryError: '',
        librarySaved: false,
        libraryNote: '',
        libraryPreviewName: '',
        libraryPreviewResult: null,
        _libraryPreviewTimer: null,

        // System settings (admin)
        systemSettings: null,  // full GET/PUT response: {settings, locked, persist, readonly, warnings}
        systemForm: null,      // editable copy of systemSettings.settings, list fields as comma strings
        systemError: '',
        systemNotice: '',

        // Mode
        appMode: localStorage.getItem('mxirc_mode') || 'simple',
        dateFormat: localStorage.getItem('mxirc_date_format') || 'DD-MM-YYYY HH:MM:SS',

        // Channel configs map: channelKey -> download_channel
        _channelConfigs: {},
        // Realm configs map: channelKey -> realm object {id, name, display_name, download_channel, search_command}
        _realmConfigs: {},
        // Settings - Realms (replaces settingsChannels)
        realms: [],
        settingsRealms: [],
        indexImport: { busy: false, result: null, error: '' },
        backup: { srv: {}, realm: {}, settings: true, file: null, fileName: '', items: null,
                  def: 'skip', decisions: {}, results: null, open: {}, error: '', busy: false },
        realmForm: { id: null, server_id: null, name: '', display_name: '', search_command: '', download_channel: '', search_bot: '', search_timeout: 10, auto_join: false, enabled: true },
        showRealmForm: false,
        pendingDiscoveredId: null,
        discovery: {},        // { [serverId]: { channels: [], scan: {} } }
        discoveryUnseen: {},  // { [serverId]: count }
        quickAdd: { open: false, url: '', nick: '', realmId: '', busy: false, error: '', result: '' },
        discSort: { col: 'users', dir: 'desc' },
        debugBots: localStorage.getItem('mxirc_debug_bots') === '1', // Settings → General
        botDebug: null,         // { server_id, bot } shown in the debug drawer
        dlBotNote: {},          // download id -> latest notice from its bot (queue position, errors, …)
        discoveryPreview: null, // { server_id, channel, partner, role, row_id, busy, error }

        // Active server (for server view)
        activeServerObj: null,

        // Server view
        serverMessages: {},  // keyed by server_id, value: [{timestamp,nick,text,msg_type}]
        serverMsgLoading: {},

        // Channel view
        _channelLayout: {},   // NOTE: underscore prefix to avoid collision with channelLayout() method
        activeChannelTab: {},
        userLists: {},
        userListLoading: {},
        selectedUser: null,

        // Dir picker
        dirPickerOpen: false,
        usage: null, // disk usage modal: { dir, parent, root, entries, loading, error }
        dirPickerPath: '/',
        dirPickerEntries: [],
        dirPickerCallback: null,

        // File manager
        fileRootsList: [],
        fileManagerDir: null,
        fileManagerRoot: '',
        fileManagerHighlight: null,
        _fmHighlightTimer: null,
        fileManagerEntries: [],
        fileManagerLoading: false,
        fileManagerParent: '',
        fileManagerError: '',
        fileManagerErrors: {},
        fmViewer: null,        // { name, url, download, kind, error, x, y, max }
        _fmDrag: null,         // { dx, dy } while the viewer title bar is dragged
        fmExtractDialog: null, // { name, deleteArchive }
        // A finished download whose name is taken (status 'conflict').
        conflictDialog: null,  // { id, name, path, remember, canRemember, busy, error }
        _conflictDismissed: false, // closed without a decision: don't open by itself
        _resolvingId: null,        // row of the last resolve request …
        _askedAgain: false,        // … and whether it came back with a new question meanwhile
        fileManagerFilter: '',
        fileManagerSort: { col: 'name', dir: 'asc' },
        fileManagerSelected: {},
        fileManagerSelectAll: false,
        fileManagerRename: { name: null, value: '' },
        fileManagerNewFolderOpen: false,
        fileManagerNewFolderName: '',
        fileManagerDragOverPath: null,
        _fmConfirm: null,
        _fmConfirmTimer: null,
        _fmDragNames: null,

        // Errors
        errors: [],
        unreadErrors: 0,

        // Stats
        statsSummary: null,
        statsHistory: [],
        statsHistoryOffset: 0,
        statsLoading: false,
        indexDetail: null,

        // Sidebar mobile
        sidebarOpen: false,

        // Stats-only setting
        statsOnlyDefault: false,

        // Download button state tracking: "serverID:packNumber" → 'queuing'|'queued'
        _downloadingKeys: {},
        _dlSelected: {},
        _dlSelectAll: false,
        _dlConfirm: null,
        _dlConfirmTimer: null,

        // Setup wizard
        setupRequired: false,
        setupMappings: [],  // [{old_dir, new_dir, suggestion}]
        setupBanner: false,

        // Auth
        me: null,
        authMode: '',
        guide: { order: [], sections: {}, full: '' },
        helpOpen: {},      // anchor → bool for this view visit
        authForm: { username: '', password: '', password2: '', error: '' },
        users: [],
        newUser: { username: '', password: '', role: 'user' },
        get isAdmin() { return !!this.me && this.me.role === 'admin'; },

        // Filesystem capabilities (Task 10 backend)
        caps: null,
        get capIssues() {
            if (!this.caps) return [];
            const names = { downloads: 'Downloads', library: 'Library sorting', library_read: 'Library browsing', library_config: 'Library settings', logging: 'Channel logging' };
            return Object.keys(names).filter(k => this.caps[k] && !this.caps[k].ok)
                .map(k => ({ name: names[k], reason: this.caps[k].reason }));
        },
        capFix(reason) {
            const m = /: (\/\S+)/.exec(reason || '');
            let dir = m ? m[1] : '<dir>';
            dir = dir.replace(/[()]+$/, '');
            return this.caps && this.caps.docker
                ? 'Make the host directory mounted at ' + dir + ' writable by PUID:PGID from .env (or set PUID/PGID to its owner), then docker compose up -d'
                : 'Pick a directory xirc can write to in Settings → System, or give the user xirc runs as write access to ' + dir;
        },
        rootWritable(path) {
            if (!this.caps) return true;
            const r = (this.caps.roots || []).find(x => path === x.path || path.startsWith(x.path + '/'));
            return !r || r.write;
        },
        async loadCaps() { this.caps = await api.getCapabilities().catch(() => null); },
        async recheckCaps() { this.caps = await api.recheckCapabilities().catch(() => this.caps); },

        // Pattern settings
        patternSettingsList: [],
        patternScopeOptions: [],   // [{label, server_id, channel}] built from all servers+realms
        patternTagEdit: { id: null, value: '' },
        patternImportMsg: '',
        patternImportError: false,
        patternTesterLine: '',
        patternTesterResult: null,
        exportPatternsDialog: { open: false, json: '', copied: false },

        // Global search filter (advanced mode)
        globalSearchServerId: '',

        // Search mode: 'live' hits IRC bots; 'index' searches the persistent,
        // self-collected catalog built from past live searches (instant, offline).
        searchMode: 'index',
        indexStats: { total_files: 0 },

        // Disk stats
        diskStats: [],

        // --- Computed helpers ---

        serverStatus(serverId) {
            const s = this.ircStatus[serverId];
            if (!s) return 'disconnected';
            // The server still calls it "disconnected" while it waits to try again.
            return s.retrying ? 'retrying' : s.status;
        },

        // Hover text for status dots/badges: since when, lag, reconnects, last error.
        serverStatusTitle(serverId) {
            const s = this.ircStatus[serverId] || {};
            const status = this.serverStatus(serverId) || 'disconnected';
            const lines = [];
            if (status === 'connected') {
                lines.push('Connected' + (s.connected_at
                    ? ' since ' + formatTime(s.connected_at) + ' (' + formatDuration(s.connected_at, new Date().toISOString()) + ')'
                    : ''));
                if (s.lag_ms) lines.push('Lag: ' + s.lag_ms + ' ms');
            } else if (status === 'connecting') {
                lines.push('Connecting… registering with the IRC server can take a minute');
            } else if (status === 'retrying') {
                lines.push('Retrying: waiting for the next connection attempt');
            } else {
                lines.push('Disconnected');
            }
            if (s.reconnect_count) lines.push('Reconnect attempts: ' + s.reconnect_count);
            if (status !== 'connected') {
                const e = this.errors.find(e => e.server_id === serverId && e.error_type === 'irc_disconnect');
                if (e) lines.push('Last error (' + formatTime(e.timestamp) + '): ' + e.message);
                if (e && /first record does not look like a TLS handshake/.test(e.message)) {
                    lines.push('Hint: TLS is on but this port is plain-text; TLS usually runs on 6697.');
                }
            }
            return lines.join('\n');
        },

        channelKey(serverId, channel) {
            return serverId + ':' + channel;
        },

        currentChannelMessages() {
            void this._msgVersion; // track _msgVersion so x-for re-evaluates when messages arrive
            if (!this.activeServer || !this.activeChannel) return [];
            return this.ircMessages[this.channelKey(this.activeServer, this.activeChannel)] || [];
        },

        currentServerMessages(serverId) {
            void this._msgVersion; // track _msgVersion so x-for re-evaluates when messages arrive
            if (!serverId) return [];
            return this.serverMessages[serverId] || [];
        },

        currentDownloadChannelMessages() {
            void this._msgVersion;
            if (!this.activeServer || !this.activeChannel) return [];
            const dlChan = this.downloadChannelForCurrent();
            if (!dlChan) return [];
            return this.ircMessages[this.channelKey(this.activeServer, dlChan)] || [];
        },

        // --- Navigation ---

        setView(view) {
            this.helpOpen = {};
            this.activeView = view;
            if (view === 'settings') {
                this.showServerForm = false;
                this.showChannelForm = false;
                this.loadSettingsData();
            } else if (view === 'files') {
                this.loadFileRoots();
                this._dlTargetsLoaded = false; // move targets may have changed on disk
                this.loadDownloadTargets();
            }
        },

        selectChannel(serverId, channelName) {
            this.activeServer = serverId;
            this.activeChannel = channelName;
            this.activeView = 'channel';
            this.loadChannelMessages(serverId, channelName);
            // Also pre-load download channel if one is configured
            const dlKey = this.channelKey(serverId, channelName);
            const dlChan = this._channelConfigs && this._channelConfigs[dlKey];
            if (dlChan && dlChan !== channelName) {
                this.loadChannelMessages(serverId, dlChan);
            }
        },

        async loadChannelMessages(serverId, channelName) {
            const key = this.channelKey(serverId, channelName);
            try {
                const msgs = await api.getIRCMessages(serverId, channelName, null, 200);
                if (Array.isArray(msgs)) {
                    this.ircMessages = Object.assign({}, this.ircMessages, {
                        [key]: msgs
                            .map(m => ({ nick: m.nick, message: m.text || m.message || '', timestamp: m.timestamp, msg_type: m.msg_type || 'privmsg' }))
                            .filter(m => !(m.msg_type === 'raw' && formatRawLine(m.message) === ''))
                    });
                    this._msgVersion++;
                }
            } catch(e) {
                console.error('loadChannelMessages', e);
            }
        },

        async loadMoreChannelMessages(serverId, channelName) {
            const key = this.channelKey(serverId, channelName);
            const existing = this.ircMessages[key] || [];
            if (existing.length === 0) return;
            const oldest = existing[0].timestamp;
            try {
                const msgs = await api.getIRCMessages(serverId, channelName, oldest, 200);
                if (msgs && msgs.length > 0) {
                    const normalized = msgs
                        .map(m => ({ nick: m.nick, message: m.text || m.message || '', timestamp: m.timestamp, msg_type: m.msg_type || 'privmsg' }))
                        .filter(m => !(m.msg_type === 'raw' && formatRawLine(m.message) === ''));
                    this.ircMessages = Object.assign({}, this.ircMessages, {
                        [key]: normalized.concat(existing)
                    });
                    this._msgVersion++;
                }
            } catch(e) {
                console.error('loadMoreChannelMessages', e);
            }
        },

        toggleServer(serverId) {
            this.expandedServers[serverId] = !this.expandedServers[serverId];
        },

        expandAllServers() {
            for (const srv of this.servers) this.expandedServers[srv.id] = true;
        },

        collapseAllServers() {
            for (const srv of this.servers) this.expandedServers[srv.id] = false;
        },

        isExpanded(serverId) {
            return !!this.expandedServers[serverId];
        },

        setMode(mode) {
            this.appMode = mode;
            localStorage.setItem('mxirc_mode', mode);
        },

        // --- Channel discovery ---

        async loadDiscovery(serverId) {
            try {
                const r = await api.getDiscovery(serverId);
                this.discovery = Object.assign({}, this.discovery, {
                    [serverId]: { channels: r.channels || [], scan: r.scan || {} }
                });
            } catch (e) { console.error('loadDiscovery', e); }
        },

        async loadDiscoveryUnseen() {
            if (!this.isAdmin) return;
            try {
                const r = await api.getDiscoveryUnseen();
                this.discoveryUnseen = r || {};
            } catch (e) { console.error('loadDiscoveryUnseen', e); }
        },

        discoveryUnseenTotal() {
            return Object.values(this.discoveryUnseen).reduce((a, n) => a + n, 0);
        },

        discoveryRunning(serverId) {
            const st = ((this.discovery[serverId] || {}).scan || {}).state;
            return st === 'listing' || st === 'joining';
        },

        async scanDiscovery(serverId) {
            try {
                const scan = await api.startDiscovery(serverId);
                const cur = this.discovery[serverId] || { channels: [] };
                this.discovery = Object.assign({}, this.discovery, { [serverId]: { channels: cur.channels, scan } });
            } catch (e) { alert(e.message || 'Scan failed'); }
        },

        async cancelDiscovery(serverId) {
            try { await api.cancelDiscovery(serverId); } catch (e) { alert(e.message || 'Stop failed'); }
        },

        async dismissDiscovered(row) {
            try {
                await api.dismissDiscovered(row.id);
                const d = this.discovery[row.server_id];
                if (d) d.channels = d.channels.filter(c => c.id !== row.id);
            } catch (e) { alert(e.message || 'Dismiss failed'); }
        },

        async addDiscoveredAsRealm(row) {
            // Same rule as discovery.RealmPrefill.
            const [name, dl] = row.type === 'download' && row.partner ? [row.partner, row.channel] : [row.channel, row.partner || ''];
            this.settingsTab = 'realms';
            this.setView('settings');
            await this.loadSettingsRealms(row.server_id);
            const low = s => (s || '').toLowerCase();
            const want = [low(name), low(dl)].filter(Boolean);
            const existing = this.settingsRealms.find(r =>
                want.includes(low(r.name)) || want.includes(low(r.download_channel)));
            if (existing) {
                this.openRealmForm(existing);
                if (!this.realmForm.name) this.realmForm.name = name;
                if (!this.realmForm.download_channel) this.realmForm.download_channel = dl;
            } else {
                this.openRealmForm(null);
                this.realmForm.name = name;
                this.realmForm.download_channel = dl;
            }
            this.pendingDiscoveredId = row.id;
        },

        // --- Bot debug mode: per-bot DM traffic (requests, notices, CTCP) ---

        setDebugBots(on) {
            this.debugBots = on;
            try { localStorage.setItem('mxirc_debug_bots', on ? '1' : '0'); } catch (e) {}
            if (on) this.loadDownloads(); else this.botDebug = null;
        },

        // Bots we've requested packs from in this realm, plus its search bot.
        botsForRealm(serverId, realm) {
            const chans = [realm.name, realm.download_channel].filter(Boolean).map(c => c.toLowerCase());
            const seen = {}, out = [];
            const add = n => { if (n && !seen[n.toLowerCase()]) { seen[n.toLowerCase()] = true; out.push(n); } };
            add(realm.search_bot);
            for (const d of this.downloads) {
                if (d.server_id === serverId && chans.includes((d.channel || '').toLowerCase())) add(d.bot_nick);
            }
            return out.sort((a, b) => a.toLowerCase() < b.toLowerCase() ? -1 : 1);
        },

        openBotDebug(serverId, realm, bot) {
            if (!(this.activeServer === serverId && this.activeChannel === realm.name && this.activeView === 'channel')) {
                this.selectRealm(serverId, realm.name);
            }
            this.botDebug = { server_id: serverId, bot };
            this.loadChannelMessages(serverId, bot);
        },

        botDebugMessages() {
            const b = this.botDebug;
            if (!b) return [];
            // Live WS keys keep the server's spelling; match the nick case-insensitively.
            const want = this.channelKey(b.server_id, b.bot).toLowerCase();
            const keys = Object.keys(this.ircMessages).filter(k => k.toLowerCase() === want);
            if (keys.length === 1) return this.ircMessages[keys[0]];
            return keys.flatMap(k => this.ircMessages[k]).sort((x, y) => (x.timestamp < y.timestamp ? -1 : 1));
        },

        // A bot's private reply (queue position, "Sending you pack", refusals) is
        // shown under its waiting download, so XDCC QUEUE answers land in place.
        _noteBotReply(data) {
            const ch = data.channel || '';
            const type = (data.data && data.data.type) || '';
            if (!ch || '#&!+'.includes(ch[0]) || !['notice', 'privmsg', 'refused'].includes(type)) return;
            const text = data.message || (data.data && data.data.message) || '';
            const low = ch.toLowerCase();
            for (const d of this.downloads) {
                if (d.server_id === data.server_id && (d.bot_nick || '').toLowerCase() === low &&
                    (d.status === 'queued' || d.status === 'downloading')) {
                    this.dlBotNote = Object.assign({}, this.dlBotNote, { [d.id]: { text, refused: type === 'refused' } });
                }
            }
        },

        async queueStatus(dl) {
            this.dlBotNote = Object.assign({}, this.dlBotNote, { [dl.id]: { text: 'Asking ' + dl.bot_nick + '…' } });
            try { await api.downloadQueueStatus(dl.id); }
            catch (e) { this.dlBotNote = Object.assign({}, this.dlBotNote, { [dl.id]: { text: e.message || 'Status request failed', refused: true } }); }
        },

        // Numbers and dates sort biggest/newest first on the first click.
        discSortBy(col) {
            const s = this.discSort;
            if (s.col !== col && ['users', 'first_seen', 'last_seen'].includes(col)) { s.col = col; s.dir = 'desc'; }
            else this._sortToggle(s, col);
        },
        discSortIndicator(col) { return this._sortArrow(this.discSort, col); },
        sortedDiscovery(serverId) {
            const { col, dir } = this.discSort;
            const rows = ((this.discovery[serverId] || {}).channels || []).slice();
            const key = r => col === 'users' ? (r.users || 0)
                : col.endsWith('_seen') ? (Date.parse(r[col]) || 0)
                : String(r[col] || '').toLowerCase();
            rows.sort((a, b) => { const x = key(a), y = key(b); return (x < y ? -1 : x > y ? 1 : 0) * (dir === 'asc' ? 1 : -1); });
            return rows;
        },

        // Preview: join the discovered channel (and its partner) and show it in
        // the channel view, with a bar to save it as a realm from there.
        previewDiscovered(row) {
            this.discoveryPreview = { server_id: row.server_id, channel: row.channel, partner: row.partner || '',
                role: row.type === 'download' ? 'download' : 'chat', row_id: row.id, busy: false, error: '' };
            this._applyDiscoveryPreview(true);
        },

        // [realm name, download channel] for the preview — same rule as discovery.RealmPrefill.
        _previewPair(p) {
            const partner = (p.partner || '').trim();
            if (!partner) return [p.channel, ''];
            return p.role === 'download' ? [partner, p.channel] : [p.channel, partner];
        },

        _applyDiscoveryPreview(join) {
            const p = this.discoveryPreview;
            if (!p) return;
            const [name, dl] = this._previewPair(p);
            for (const ch of [p.channel, (p.partner || '').trim()].filter(Boolean)) {
                const k = this.channelKey(p.server_id, ch);
                if (!this._realmConfigs[k]) delete this._channelConfigs[k];
                if (join) api.joinChannel(p.server_id, ch).catch(console.error);
            }
            if (dl) this._channelConfigs[this.channelKey(p.server_id, name)] = dl;
            this.selectChannel(p.server_id, name);
            if (join) setTimeout(() => {
                for (const ch of [name, dl].filter(Boolean)) {
                    this.loadChannelMessages(p.server_id, ch);
                    this.loadUserList(p.server_id, ch);
                }
            }, 1500);
        },

        previewActive() {
            const p = this.discoveryPreview;
            if (!p || !this.isAdmin || this.activeView !== 'channel' || p.server_id !== this.activeServer) return false;
            return this._previewPair(p)[0] === this.activeChannel && !this._realmConfigs[this.channelKey(p.server_id, this.activeChannel)];
        },

        async saveDiscoveryPreview() {
            const p = this.discoveryPreview;
            const [name, dl] = this._previewPair(p);
            p.busy = true; p.error = '';
            try {
                await api.createRealm({ server_id: p.server_id, name, display_name: '', key: '', search_command: '',
                    download_channel: dl, search_bot: '', search_timeout: 10, auto_join: true, enabled: true });
                if (p.row_id) api.markDiscoveredAdded(p.row_id).then(() => this.loadDiscovery(p.server_id)).catch(console.error);
                this.discoveryPreview = null;
                await this.loadServersAndRealms();
                this.selectRealm(p.server_id, name);
            } catch (e) {
                p.error = e.message || 'Save failed';
            } finally {
                p.busy = false;
            }
        },

        leaveDiscoveryPreview() {
            const p = this.discoveryPreview;
            for (const ch of [p.channel, (p.partner || '').trim()].filter(Boolean)) {
                api.sendRaw(p.server_id, 'PART ' + ch).catch(console.error);
            }
            this.discoveryPreview = null;
            this.selectServer(this.servers.find(s => s.id === p.server_id) || { id: p.server_id });
        },

        openQuickAdd() {
            const nick = (this.servers.find(s => s.nickname) || {}).nickname || '';
            const cur = this.activeChannel && this._realmConfigs[this.channelKey(this.activeServer, this.activeChannel)];
            this.quickAdd = { open: true, url: '', nick: nick, realmId: cur ? String(cur.id) : '', busy: false, error: '', result: '' };
        },

        quickAddIsMsg() {
            const p = parseMsgCommands(this.quickAdd.url);
            return p.cmds.length > 0 && !p.bad.length;
        },

        // Quick add of /msg <bot> xdcc send #N: queued in the realm picked in the dialog.
        async quickAddMsg() {
            const q = this.quickAdd;
            const r = this._msgLinks(q.url, q.realmId);
            if (r.error) { q.error = r.error; return; }
            q.busy = true; q.error = ''; q.result = '';
            try {
                const res = await api.queueLinks(r.text);
                if (res.skipped && res.skipped.length) {
                    q.error = res.skipped.map(s => s.reason).join('; ');
                }
                q.result = res.queued + ' queued';
                this.loadDownloads();
                if (res.queued && !q.error) q.open = false;
            } catch (e) {
                q.error = e.message || 'Queue failed';
            } finally {
                q.busy = false;
            }
        },

        // Quick add: irc://host[:port]/#channel → server (created if unknown) + realm per channel.
        async quickAddIrc() {
            const q = this.quickAdd;
            if (this.quickAddIsMsg()) return this.quickAddMsg();
            const u = parseIrcUrl(q.url);
            if (!u) { q.error = 'Expected irc://irc.example.net/#channel or /msg <bot> xdcc send #<pack>'; return; }
            q.busy = true; q.error = '';
            try {
                let srv = this.servers.find(s => (s.host || '').toLowerCase() === u.host);
                const created = !srv;
                if (created) {
                    if (!q.nick.trim()) throw new Error('Enter a nickname for the new server');
                    srv = await api.createServer({ name: u.host, host: u.host, port: u.port, ssl: u.ssl, tls_verify: true, nickname: q.nick.trim(),
                        auto_connect: true, enabled: true, auth_method: 'none', auth_password: '',
                        discovery_mode: 'normal', discovery_on_connect: false });
                }
                const existing = ((await api.getRealms(srv.id)) || []).map(r => (r.name || '').toLowerCase());
                for (const ch of u.channels) {
                    if (existing.includes(ch.toLowerCase())) continue;
                    await api.createRealm({ server_id: srv.id, name: ch, display_name: '', key: '', search_command: '',
                        download_channel: '', search_bot: '', search_timeout: 10, auto_join: true, enabled: true });
                }
                if (created || this.serverStatus(srv.id) !== 'connected') {
                    await api.connectServer(srv.id); // auto_join realms are joined on connect
                }
                await this.loadServersAndRealms();
                q.open = false;
                const s2 = this.servers.find(s => s.id === srv.id) || srv;
                if (u.channels.length) this.selectRealm(s2.id, u.channels[0]);
                else this.selectServer(s2);
            } catch (e) {
                q.error = e.message || 'Quick add failed';
            } finally {
                q.busy = false;
            }
        },

        // Aggressive mode joins every channel on the network: confirm first.
        onDiscoveryModeChange() {
            if (this.serverForm.discovery_mode !== 'aggressive') return;
            if (!confirm('Aggressive discovery joins every channel on this network and stays in each for the configured time. Network operators may treat this as spam, and it can get you throttled or banned. It also adds traffic and load on this machine. Enable it?')) {
                this.serverForm.discovery_mode = 'normal';
            }
        },

        // --- Server view ---

        async selectServer(server) {
            this.activeServerObj = server;
            this.activeServer = server.id;
            this.activeChannel = null;
            this.activeView = 'server';
            if (this.isAdmin) {
                this.loadDiscovery(server.id).then(() => api.markDiscoverySeen(server.id))
                    .then(() => this.loadDiscoveryUnseen()).catch(console.error);
            }
            await this.loadServerMessages(server.id);
        },

        async loadServerMessages(serverId) {
            this.serverMsgLoading[serverId] = true;
            try {
                const msgs = await api.getIRCMessages(serverId, '', null, 200);
                this.serverMessages = Object.assign({}, this.serverMessages, {
                    [serverId]: Array.isArray(msgs) ? msgs : []
                });
                this._msgVersion++;
            } catch(e) {
                console.error('loadServerMessages', e);
            } finally {
                this.serverMsgLoading[serverId] = false;
            }
        },

        async loadMoreServerMessages(serverId) {
            const existing = this.serverMessages[serverId] || [];
            if (existing.length === 0) return;
            const oldest = existing[0].timestamp;
            try {
                const msgs = await api.getIRCMessages(serverId, '', oldest, 200);
                if (msgs && msgs.length > 0) {
                    this.serverMessages = Object.assign({}, this.serverMessages, {
                        [serverId]: msgs.concat(existing)
                    });
                    this._msgVersion++;
                }
            } catch(e) {
                console.error('loadMoreServerMessages', e);
            }
        },

        // --- Channel layout ---

        channelLayout(key) {
            return this._channelLayout[key] || 'single';
        },
        setChannelLayout(key, layout) {
            this._channelLayout = Object.assign({}, this._channelLayout, {[key]: layout});
            localStorage.setItem('mxirc_layout_' + key, layout);
        },
        activeTab(key) {
            return this.activeChannelTab[key] || 'chat';
        },
        setActiveTab(key, tab) {
            this.activeChannelTab = Object.assign({}, this.activeChannelTab, {[key]: tab});
            // Pre-load download channel messages when switching to Bot IRC tab
            if (tab === 'download' && this.activeServer && this.activeChannel) {
                const dlChan = this.downloadChannelForCurrent();
                if (dlChan && dlChan !== this.activeChannel) {
                    this.loadChannelMessages(this.activeServer, dlChan);
                }
            }
        },

        // --- User list ---

        async loadUserList(serverId, channel) {
            const key = this.channelKey(serverId, channel);
            this.userListLoading[key] = true;
            try {
                const res = await api.getIRCNames(serverId, channel);
                this.userLists[key] = res && res.nicks ? res.nicks : [];
            } catch(e) {
                console.error('loadUserList', e);
            } finally {
                this.userListLoading[key] = false;
            }
        },

        selectUser(nick) {
            this.selectedUser = this.selectedUser === nick ? null : nick;
        },

        isUserSelected(nick) {
            return this.selectedUser === nick;
        },

        userHighlightClass(nick) {
            return this.selectedUser && nick === this.selectedUser ? 'bg-yellow-100 font-bold' : '';
        },

        // --- Channel helpers ---

        currentChannelHasDownloadChannel() {
            if (!this.activeServer || !this.activeChannel) return false;
            const dl = this.downloadChannelForCurrent();
            return dl && dl !== this.activeChannel;
        },

        downloadChannelForCurrent() {
            return this._channelConfigs && this._channelConfigs[this.channelKey(this.activeServer, this.activeChannel)];
        },

        sendIrcToChannel(serverId, channel) {
            const text = this.ircInput.trim();
            if (!text || !serverId || !channel) return;
            this.ircInput = '';
            api.sendMessage(serverId, channel, text).catch(console.error);
        },

        // Returns array of realm objects for a server (from _realmConfigs)
        realmsForServer(serverId) {
            const result = [];
            const seen = {};
            for (const key in this._realmConfigs) {
                const cfg = this._realmConfigs[key];
                if (cfg.server_id === serverId && !seen[cfg.name]) {
                    seen[cfg.name] = true;
                    result.push(cfg);
                }
            }
            result.sort(function(a, b) {
                var na = (a.display_name || a.name).toLowerCase();
                var nb = (b.display_name || b.name).toLowerCase();
                return na < nb ? -1 : na > nb ? 1 : 0;
            });
            return result;
        },

        // Display name for a realm channel
        realmDisplayName(serverId, channelName) {
            const cfg = this._realmConfigs[this.channelKey(serverId, channelName)];
            return cfg ? (cfg.display_name || cfg.name) : channelName;
        },

        selectRealm(serverId, channelName) {
            this.selectChannel(serverId, channelName);
            if (!this.isAdmin) return; // /irc/join is admin-only; messages already loaded above
            const realm = this._realmConfigs[this.channelKey(serverId, channelName)];
            api.joinChannel(serverId, channelName)
                .then(() => setTimeout(() => {
                    this.loadChannelMessages(serverId, channelName);
                    this.loadUserList(serverId, channelName);
                }, 1500))
                .catch(console.error);
            if (realm && realm.download_channel && realm.download_channel !== channelName) {
                api.joinChannel(serverId, realm.download_channel)
                    .then(() => setTimeout(() => {
                        this.loadChannelMessages(serverId, realm.download_channel);
                        this.loadUserList(serverId, realm.download_channel);
                    }, 1500))
                    .catch(console.error);
            }
        },

        reconnectServer(serverId) {
            api.connectServer(serverId).catch(e => console.warn('reconnect failed', e));
        },

        rejoinChannel(serverId, channel) {
            api.joinChannel(serverId, channel).catch(e => console.warn('rejoin failed', e));
        },

        // Send message to a channel with slash command support
        sendToChannel(serverId, channel) {
            const text = this.ircInput.trim();
            if (!text || !serverId || !channel) return;
            this.ircInput = '';
            if (text.startsWith('/')) {
                api.sendRaw(serverId, text.slice(1)).catch(console.error);
            } else {
                api.sendMessage(serverId, channel, text).catch(console.error);
            }
        },

        // Send raw command to server (for server view input)
        sendToServer(serverId) {
            const text = this.ircInput.trim();
            if (!text || !serverId) return;
            this.ircInput = '';
            // "/cmd" and bare "cmd" are both raw IRC; the server echoes it into this stream.
            api.sendRaw(serverId, text.startsWith('/') ? text.slice(1) : text).catch(e => {
                const msgs = (this.serverMessages[serverId] || []).concat([
                    { nick: '', message: 'Command failed: ' + e.message, timestamp: new Date().toISOString(), msg_type: 'raw' }]);
                this.serverMessages = Object.assign({}, this.serverMessages, { [serverId]: msgs });
                this._msgVersion++;
            });
        },

        // --- IRC actions ---

        // Add a message to the local channel buffer (client-side echo for sent messages).
        // msgType 'raw' renders as an unprefixed system line (no nick), used for local notices.
        _localEcho(serverId, channel, nick, text, msgType) {
            const key = this.channelKey(serverId, channel);
            const existing = this.ircMessages[key] || [];
            const msg = { nick, message: text, timestamp: new Date().toISOString(), msg_type: msgType || 'privmsg' };
            this.ircMessages = Object.assign({}, this.ircMessages, { [key]: existing.concat([msg]) });
            this._msgVersion++;
            setTimeout(() => {
                const el = document.querySelector('[x-ref="ircLog"]');
                if (el) el.scrollTop = el.scrollHeight;
            }, 0);
        },

        async sendIrc() {
            const text = this.ircInput.trim();
            if (!text || !this.activeServer) return;
            this.ircInput = '';
            if (text.startsWith('/')) {
                if (!this.isAdmin) {
                    this._localEcho(this.activeServer, this.activeChannel, '', 'Commands (/...) are available to admins only', 'raw');
                    return;
                }
                try {
                    await api.sendRaw(this.activeServer, text.slice(1));
                } catch (e) {
                    this._localEcho(this.activeServer, this.activeChannel, '', 'Command failed: ' + e.message, 'raw');
                }
            } else {
                if (!this.activeChannel) return;
                // Intercept search command (e.g. "!s query")
                const realmCfg = this._realmConfigs[this.channelKey(this.activeServer, this.activeChannel)];
                const searchCmd = (realmCfg && realmCfg.search_command) ? realmCfg.search_command : null;
                if (searchCmd && text.startsWith(searchCmd + ' ')) {
                    const query = text.slice(searchCmd.length + 1).trim();
                    if (query) {
                        const srv = this.servers.find(function(s) { return s.id === this.activeServer; }.bind(this));
                        this._localEcho(this.activeServer, this.activeChannel, (srv && srv.nickname) || 'me', text);
                        this.searchQuery = query;
                        this.setActiveTab(this.channelKey(this.activeServer, this.activeChannel), 'search');
                        this.runGlobalSearch();
                        return;
                    }
                }
                const srv = this.servers.find(function(s) { return s.id === this.activeServer; }.bind(this));
                this._localEcho(this.activeServer, this.activeChannel, (srv && srv.nickname) || 'me', text);
                await api.sendMessage(this.activeServer, this.activeChannel, text);
            }
        },

        // --- Search ---

        async runSearch() {
            if (!this.activeServer || !this.activeChannel || !this.realmSearchQuery.trim()) return;
            const token = ++this.searchToken;
            this.searchRunning = true;
            this.searchBotWarning = null;
            this.searchResults = [];
            this._searchSel = {};
            this.selectedUser = null;
            this._searchDisplayLimit = 200;
            const searchStarted = Date.now();
            this._searchSince = searchStarted;
            try {
                var searchBot = null;
                var searchTimeout = 10;
                try {
                    var startRes = await api.startSearch(this.activeServer, this.activeChannel, this.realmSearchQuery);
                    searchBot = startRes && startRes.search_bot;
                    searchTimeout = (startRes && startRes.search_timeout > 0) ? startRes.search_timeout : 10;
                    // Local echo: inject the sent command as an outgoing message in the channel
                    const realmCfgEcho = this._realmConfigs[this.channelKey(this.activeServer, this.activeChannel)];
                    const echoCmd = ((realmCfgEcho && realmCfgEcho.search_command) || '!s') + ' ' + this.realmSearchQuery;
                    const echoKey = this.channelKey(this.activeServer, this.activeChannel);
                    const echoMsgs = (this.ircMessages[echoKey] || []).concat([{
                        nick: 'you',
                        message: echoCmd,
                        timestamp: new Date().toISOString(),
                        msg_type: 'privmsg',
                        local: true,
                    }]);
                    this.ircMessages = Object.assign({}, this.ircMessages, { [echoKey]: echoMsgs });
                    this._msgVersion++;
                } catch(e) {
                    console.error('startSearch failed', e);
                }
                var results = [];
                var maxAttempts = Math.max(searchTimeout * 2, 30);
                for (var attempt = 0; attempt < maxAttempts; attempt++) {
                    await new Promise(function(resolve) { setTimeout(resolve, 1000); });
                    if (token !== this.searchToken) {
                        return;
                    }
                    var res = await api.getSearchResults(this.realmSearchQuery, this.activeServer, this.activeChannel);
                    results = Array.isArray(res) ? res : [];
                    if (searchBot && !this.searchBotWarning && (Date.now() - searchStarted > searchTimeout * 1000) && results.length === 0) {
                        this.searchBotWarning = 'No response from ' + searchBot + ' after ' + searchTimeout + 's — check bot name in realm settings';
                    }
                    if (results.length > 0) break;
                }
                if (token !== this.searchToken) {
                    return;
                }
                this.searchResults = results;
            } catch (e) {
                console.error('search error', e);
            } finally {
                if (token === this.searchToken) this.searchRunning = false;
            }
        },

        async loadSavedSearches() {
            try {
                var res = await api.getSavedSearches();
                this.savedSearches = Array.isArray(res) ? res : [];
            } catch (e) {
                console.error('loadSavedSearches error', e);
            }
        },

        async bookmarkSearch() {
            // In realm context use realmSearchQuery; otherwise use global searchQuery
            const query = (this.activeChannel && this.realmSearchQuery.trim()) ? this.realmSearchQuery.trim() : this.searchQuery.trim();
            if (!query) return;
            try {
                await api.createSavedSearch({
                    name: query,
                    query: query,
                    server_id: this.activeServer || 0,
                    channel: this.activeChannel || '',
                });
                await this.loadSavedSearches();
            } catch (e) {
                console.error('bookmarkSearch error', e);
            }
        },

        applySavedSearch(query) {
            if (!query) return;
            this.searchQuery = query;
            this.runGlobalSearch();
        },

        // Global search across all channels (or filtered by globalSearchServerId in advanced mode).
        async runGlobalSearch() {
            if (!this.searchQuery.trim()) return;
            const token = ++this.searchToken;
            this.searchRunning = true;
            this.searchBotWarning = null;
            this.searchResults = [];
            this._searchSel = {};
            this.searchTargets = [];
            this.selectedUser = null;
            this._searchDisplayLimit = 200;
            const searchStarted = Date.now();
            this._searchSince = searchStarted;
            var searchTimeout = 10;
            try {
                for (var i = 0; i < this.servers.length; i++) {
                    var srv = this.servers[i];
                    if (this.globalSearchServerId && srv.id !== parseInt(this.globalSearchServerId)) continue;
                    var searchRealms = this.realms
                        .filter(function(realm) { return realm.server_id === srv.id && realm.enabled; });
                    var searchChannels = searchRealms.map(function(realm) { return realm.name; });
                    var channels = searchChannels.length > 0 ? searchChannels : (srv.channels || []);
                    for (var j = 0; j < channels.length; j++) {
                        // Look up realm display name for this channel
                        var realmCfg = this._realmConfigs[this.channelKey(srv.id, channels[j])];
                        var displayLabel = (realmCfg && (realmCfg.display_name || realmCfg.name)) || srv.name;
                        this.searchTargets.push({
                            server_id: srv.id,
                            server_name: srv.name,
                            display_label: displayLabel,
                            channel: channels[j],
                            status: 'pending',
                            resultCount: 0,
                            unparsedCount: 0,
                            error: null,
                            search_bot: null,
                            search_timeout: 10
                        });
                    }
                }
                if (this.searchTargets.length === 0) {
                    this.searchBotWarning = this.servers.length === 0
                        ? 'No servers configured.'
                        : 'No search channels configured — add a Realm with a search bot in Settings.';
                    return;
                }
                var startOk = 0;
                var startFail = 0;
                var startTotal = this.searchTargets.length;
                for (let k = 0; k < this.searchTargets.length; k++) {
                    this.searchTargets[k].status = 'searching';
                    api.startSearch(this.searchTargets[k].server_id, this.searchTargets[k].channel, this.searchQuery)
                        .then((r) => {
                            startOk++;
                            this.searchTargets[k].status = 'searching'; // confirmed started
                            if (r && r.search_bot) {
                                this.searchTargets[k].search_bot = r.search_bot;
                            }
                            if (r && r.search_timeout > 0) {
                                this.searchTargets[k].search_timeout = r.search_timeout;
                                if (r.search_timeout > searchTimeout) searchTimeout = r.search_timeout;
                            }
                            // Local echo: inject sent command into the channel's message list
                            const tgt = this.searchTargets[k];
                            const echoCfg = this._realmConfigs[this.channelKey(tgt.server_id, tgt.channel)];
                            const echoCmd = ((echoCfg && echoCfg.search_command) || '!s') + ' ' + this.searchQuery;
                            const echoKey = this.channelKey(tgt.server_id, tgt.channel);
                            const echoMsgs = (this.ircMessages[echoKey] || []).concat([{
                                nick: 'you',
                                message: echoCmd,
                                timestamp: new Date().toISOString(),
                                msg_type: 'privmsg',
                                local: true,
                            }]);
                            this.ircMessages = Object.assign({}, this.ircMessages, { [echoKey]: echoMsgs });
                            this._msgVersion++;
                        })
                        .catch((e) => {
                            startFail++;
                            this.searchTargets[k].status = 'error';
                            this.searchTargets[k].error = e.message || 'Failed to start search';
                            console.error('startSearch failed for target', e);
                        });
                }
                var stableCount = 0;
                var lastCount = 0;
                for (var attempt = 0; attempt < 60; attempt++) {
                    await new Promise(function(resolve) { setTimeout(resolve, 1000); });
                    if (token !== this.searchToken) {
                        return;
                    }
                    if (!this.searchBotWarning && startFail > 0 && startOk + startFail >= startTotal && startOk === 0) {
                        this.searchBotWarning = 'Search failed — IRC may not be connected. Check server status.';
                    }
                    var res = await api.getAllSearchResults(this.searchQuery, searchStarted);
                    var count = Array.isArray(res) ? res.length : 0;
                    if (Array.isArray(res) && res.length > 0) {
                        this.searchResults = res;
                        // Update per-target counts
                        for (let t = 0; t < this.searchTargets.length; t++) {
                            var target = this.searchTargets[t];
                            var targetResults = res.filter(function(r) { return r.server_id === target.server_id && r.channel === target.channel; });
                            target.resultCount = targetResults.length;
                            target.unparsedCount = targetResults.filter(function(r) { return !r.parsed; }).length;
                            if (target.status === 'searching' && targetResults.length > 0) {
                                target.status = 'done';
                            }
                        }
                        if (res.length === lastCount) {
                            stableCount++;
                            if (stableCount >= 10) break;
                        } else {
                            stableCount = 0;
                            lastCount = res.length;
                        }
                    }
                    // Per-target timeout: mark each target's status and, only when
                    // EVERY target has timed out or failed AND there are still no
                    // results anywhere, surface a warning listing each silent bot.
                    if (!this.searchBotWarning && (Date.now() - searchStarted > searchTimeout * 1000)) {
                        var silent = [];
                        var active = 0;
                        for (var t = 0; t < this.searchTargets.length; t++) {
                            var tgt = this.searchTargets[t];
                            if (tgt.status === 'error') continue;
                            active++;
                            if (tgt.resultCount === 0 && tgt.search_bot) {
                                if (tgt.status === 'searching') tgt.status = 'timeout';
                                silent.push(tgt.server_name + ':' + tgt.search_bot);
                            }
                        }
                        if (active > 0 && silent.length === active && this.searchResults.length === 0) {
                            this.searchBotWarning = 'No response from ' + silent.join(', ') + ' — check bot names in realm settings';
                        }
                    }
                }
                if (token === this.searchToken && this.searchResults.length === 0) {
                    var cached = await api.getAllSearchResults(this.searchQuery, null);
                    if (Array.isArray(cached) && cached.length > 0) {
                        this.searchResults = cached;
                    }
                }
            } catch (e) {
                console.error('global search error', e);
            } finally {
                if (token === this.searchToken) {
                    this.searchRunning = false;
                    // Mark any still-searching targets as done
                    for (var t = 0; t < this.searchTargets.length; t++) {
                        if (this.searchTargets[t].status === 'searching') {
                            this.searchTargets[t].status = 'done';
                        }
                    }
                }
            }
        },

        getServerName(serverId) {
            for (var i = 0; i < this.servers.length; i++) {
                if (this.servers[i].id === serverId) return this.servers[i].name;
            }
            return 'Server ' + serverId;
        },

        // --- Index search (self-collected, offline) ---

        setSearchMode(mode) {
            if (this.searchMode === mode) return;
            this.searchMode = mode;
            this.searchResults = [];
            this._searchSel = {};
            this.searchTargets = [];
            this.searchBotWarning = null;
            if (mode === 'index') this.loadIndexStats();
        },

        async runIndexSearch() {
            if (!this.searchQuery.trim()) return;
            const token = ++this.searchToken;
            this.searchRunning = true;
            this.searchBotWarning = null;
            this.searchResults = [];
            this._searchSel = {};
            this.searchTargets = [];
            try {
                const serverId = this.globalSearchServerId || null;
                const res = await api.searchIndex(this.searchQuery.trim(), serverId, '');
                if (token !== this.searchToken) return;
                this.searchResults = Array.isArray(res) ? res : [];
                if (this.searchResults.length === 0) {
                    this.searchBotWarning = 'No matches in the index yet — try a Live search first to build it up.';
                }
            } catch (e) {
                console.error('runIndexSearch error', e);
                if (token === this.searchToken) {
                    this.searchBotWarning = 'Index search failed: ' + (e.message || 'unknown error');
                }
            } finally {
                if (token === this.searchToken) this.searchRunning = false;
            }
        },

        async loadIndexStats() {
            try {
                const serverId = this.globalSearchServerId || null;
                const stats = await api.getIndexStats(serverId);
                this.indexStats = stats || { total_files: 0 };
            } catch (e) {
                console.error('loadIndexStats error', e);
            }
        },

        async clearSearchIndex() {
            const scopeLabel = this.globalSearchServerId ? 'this server' : 'all servers';
            if (!confirm('Clear the self-collected search index for ' + scopeLabel + '? This cannot be undone.')) return;
            try {
                const serverId = this.globalSearchServerId || null;
                await api.clearIndex(serverId);
                await this.loadIndexStats();
                this.searchResults = [];
                this._searchSel = {};
            } catch (e) {
                console.error('clearSearchIndex error', e);
            }
        },

        toggleSearchViewMode() {
            this.searchViewMode = this.searchViewMode === 'merged' ? 'grouped' : 'merged';
            localStorage.setItem('mxirc_searchViewMode', this.searchViewMode);
        },

        groupedSearchResults() {
            var groups = {};
            var rows = this.displaySearchRows();
            for (var i = 0; i < rows.length; i++) {
                var r = rows[i];
                var key = (r.server_id || 0) + ':' + (r.channel || '');
                if (!groups[key]) {
                    groups[key] = {
                        server_id: r.server_id,
                        server_name: this.getServerName(r.server_id),
                        channel: r.channel || '-',
                        results: []
                    };
                }
                groups[key].results.push(r);
            }
            // Sort by result count descending
            return Object.values(groups).sort(function(a, b) { return b.results.length - a.results.length; });
        },

        // Disk usage modal: pie of one folder's entries by size; folders drill down.
        async openUsage(dir) {
            this.usage = Object.assign({ entries: [], roots: [] }, this.usage, { loading: true, error: '' });
            try {
                var roots = this.usage.roots.length ? this.usage.roots : ((await api.fileRoots()).roots || []);
                // Default: the outermost root (nested roots are inside it).
                if (!dir) dir = roots.slice().sort((a, b) => a.length - b.length)[0];
                if (!dir) throw new Error('No destination folders configured');
                var res = await api.listFiles(dir);
                this.usage = { roots: roots, dir: res.dir, parent: res.parent, root: res.root,
                    entries: res.entries.filter(e => e.size > 0).sort((a, b) => b.size - a.size),
                    loading: false, error: '', hover: -1 };
            } catch (e) {
                this.usage = Object.assign({}, this.usage, { loading: false, error: e.message || String(e) });
            }
        },

        // Top 7 entries keep a fixed hue each; the rest fold into a gray "Other".
        usageSlices() {
            var colors = ['#338ced', '#e76624', '#00a888', '#d28e05', '#e24d8b', '#0aac23', '#9887ef'];
            var es = (this.usage && this.usage.entries) || [];
            var total = es.reduce((n, e) => n + e.size, 0);
            var slices = es.slice(0, 7).map((e, i) => ({ entry: e, name: e.name, size: e.size, color: colors[i] }));
            var rest = es.slice(7).reduce((n, e) => n + e.size, 0);
            if (rest > 0) slices.push({ name: 'Other (' + (es.length - 7) + ' items)', size: rest, color: '#8a8a9a' });
            var at = 0;
            slices.forEach(s => { s.pct = total ? s.size / total * 100 : 0; s.from = at; at += s.pct; });
            return { total: total, slices: slices };
        },

        // Slice under the pointer: angle from 12 o'clock, clockwise, as a percentage.
        usageSliceAt(ev) {
            var r = ev.currentTarget.getBoundingClientRect();
            var x = ev.clientX - r.left - r.width / 2, y = ev.clientY - r.top - r.height / 2;
            if (x * x + y * y > (r.width / 2) * (r.width / 2)) return -1;
            var pct = ((Math.atan2(x, -y) * 180 / Math.PI + 360) % 360) / 3.6;
            return this.usageSlices().slices.findIndex(s => pct >= s.from && pct < s.from + s.pct);
        },

        usageOpenSlice(s) {
            if (s && s.entry && s.entry.is_dir) this.openUsage(this.fmJoin(this.usage.dir, s.entry.name));
        },

        usagePieStyle() {
            var stops = this.usageSlices().slices.map(s => s.color + ' ' + s.from + '% ' + (s.from + s.pct) + '%');
            return 'conic-gradient(' + (stops.length ? stops.join(', ') : 'var(--border) 0 100%') + ')';
        },

        async loadDiskStats() {
            try {
                var res = await api.getStorageStats();
                this.diskStats = Array.isArray(res) ? res : [];
            } catch (e) {
                console.error('disk stats error', e);
            }
        },

        _sortToggle(sort, col) {
            if (sort.col === col) {
                sort.dir = sort.dir === 'asc' ? 'desc' : 'asc';
            } else {
                sort.col = col;
                sort.dir = 'asc';
            }
        },

        _sortArrow(sort, col) {
            if (sort.col !== col) return '';
            return sort.dir === 'asc' ? ' ▲' : ' ▼';
        },

        sortBy(col) { this._sortToggle(this.searchSort, col); },
        sortIndicator(col) { return this._sortArrow(this.searchSort, col); },

        displaySearchRows() {
            var col = this.searchSort.col;
            var dir = this.searchSort.dir;
            var arr = this.searchResults.slice();
            if (this.selectedUser) {
                arr = arr.filter(function(r) {
                    return r.bot_nick === this.selectedUser;
                }.bind(this));
            }
            arr.sort(function(a, b) {
                var av = searchSortValue(a, col);
                var bv = searchSortValue(b, col);
                if (av == null) av = '';
                if (bv == null) bv = '';
                var cmp;
                if (typeof av === 'number' && typeof bv === 'number') {
                    cmp = av - bv;
                } else {
                    av = String(av).toLowerCase();
                    bv = String(bv).toLowerCase();
                    cmp = av < bv ? -1 : av > bv ? 1 : 0;
                }
                return dir === 'asc' ? cmp : -cmp;
            });
            return arr.slice(0, this._searchDisplayLimit).map(function(r) { return normalizeSearchRow(r); });
        },

        sortedResults() { return this.displaySearchRows(); },

        seenLabel(iso) {
            if (!iso) return '-';
            var rel = formatRelativeTime(iso);
            if (rel) return rel;
            var t = Date.parse(iso);
            return isNaN(t) ? '-' : Math.floor((Date.now() - t) / 86400000) + 'd ago';
        },

        searchRowKey(r) {
            return (r.server_id || 0) + ':' + (r.bot_nick || '') + ':' + r.pack_number + ':' + (r.filename || '');
        },

        searchRowLink(r) {
            var srv = this.servers.find(function(s) { return s.id === r.server_id; });
            return formatXircLink(r, srv && srv.host);
        },

        isSearchSel(r) { return !!this._searchSel[this.searchRowKey(r)]; },

        toggleSearchSel(r) {
            var sel = Object.assign({}, this._searchSel), k = this.searchRowKey(r);
            if (sel[k]) delete sel[k]; else sel[k] = r;
            this._searchSel = sel;
        },

        searchSelCount() { return Object.keys(this._searchSel).length; },

        toggleSearchSelAll(on) {
            var sel = {};
            if (on) {
                this.displaySearchRows().filter(this.canDownload).forEach(function(r) { sel[this.searchRowKey(r)] = r; }.bind(this));
            }
            this._searchSel = sel;
        },

        async copySearchLinks(rows) {
            var text = rows.map(this.searchRowLink.bind(this)).filter(Boolean).join('\n');
            if (!text) return;
            try {
                await navigator.clipboard.writeText(text); // undefined on plain http → falls to catch
            } catch (e) {
                this.linksCopyText = text;
            }
        },

        copySelectedLinks() { this.copySearchLinks(Object.values(this._searchSel)); },

        openAddLinks() {
            this.addLinks = Object.assign(this.addLinks, { open: true, rows: null, errors: [], sel: {}, result: '', error: '' });
            const cur = this.activeChannel && this._realmConfigs[this.channelKey(this.activeServer, this.activeChannel)];
            if (!this.addLinks.realmId && cur) this.addLinks.realmId = String(cur.id);
        },

        async addLinksPreview() {
            var a = this.addLinks;
            a.busy = true; a.error = ''; a.result = '';
            try {
                var res = await api.previewLinks(a.text);
                a.rows = res.links || [];
                a.errors = res.errors || [];
                a.sel = {};
                a.rows.forEach(function(r) { if (r.status === 'ok') a.sel[r.line] = true; });
            } catch (e) {
                a.error = e.message;
            } finally {
                a.busy = false;
            }
        },

        async _addLinksSend(text) {
            var a = this.addLinks;
            a.busy = true; a.error = '';
            try {
                var res = await api.queueLinks(text);
                a.result = res.queued + ' queued' + (res.skipped && res.skipped.length ? ', ' + res.skipped.length + ' skipped' : '');
                this.loadDownloads();
                return res;
            } catch (e) {
                a.error = e.message;
            } finally {
                a.busy = false;
            }
        },

        async addLinksQueue() {
            var a = this.addLinks;
            var lines = (a.rows || []).filter(function(r) { return a.sel[r.line]; }).map(function(r) { return r.line; });
            if (!lines.length) return;
            if (await this._addLinksSend(lines.join('\n'))) await this.addLinksPreview(); // refresh statuses
        },

        async addLinksDirect() {
            var a = this.addLinks;
            var realm = this.realms.find(function(r) { return String(r.id) === String(a.realmId); });
            var srv = realm && this.servers.find(function(s) { return s.id === realm.server_id; });
            if (!realm || !srv) { a.error = 'Pick a realm'; return; }
            if (!a.bot.trim()) { a.error = 'Enter the bot nick'; return; }
            var spec = parsePackSpec(a.packs);
            if (spec.error) { a.error = spec.error; return; }
            var lines = spec.packs.map(function(n) {
                return formatXircLink({ channel: realm.download_channel || realm.name, bot_nick: a.bot.trim(), pack_number: n,
                    filename: spec.packs.length === 1 ? a.name.trim() : '' }, srv.host);
            });
            await this._addLinksSend(lines.join('\n'));
        },

        // "/msg <bot> xdcc send #<pack>" lines, queued in the realm picked for direct download.
        async addLinksMsg() {
            var r = this._msgLinks(this.addLinks.msg, this.addLinks.realmId);
            if (r.error) { this.addLinks.error = r.error; return; }
            await this._addLinksSend(r.text);
        },

        // _msgLinks turns /msg xdcc lines into xirc:// links for the realm's download channel.
        _msgLinks(text, realmId) {
            var realm = this.realms.find(function(r) { return String(r.id) === String(realmId); });
            var srv = realm && this.servers.find(function(s) { return s.id === realm.server_id; });
            if (!realm || !srv) return { error: 'Pick a realm' };
            var p = parseMsgCommands(text);
            if (p.bad.length) return { error: 'Not an xdcc send command: ' + p.bad[0] };
            if (!p.cmds.length) return { error: 'Paste a /msg <bot> xdcc send #<pack> command' };
            return { text: p.cmds.map(function(c) {
                return formatXircLink({ channel: realm.download_channel || realm.name, bot_nick: c.bot, pack_number: c.pack }, srv.host);
            }).join('\n') };
        },

        realmSearchCount() {
            var serverID = this.activeServer;
            var channel = this.activeChannel;
            return this.searchResults.filter(function(r) {
                return r.server_id === serverID && r.channel === channel;
            }).length;
        },

        realmDisplayRows() {
            var serverID = this.activeServer;
            var channel = this.activeChannel;
            var col = this.searchSort.col;
            var dir = this.searchSort.dir;
            var arr = this.searchResults.filter(function(r) {
                return r.server_id === serverID && r.channel === channel;
            });
            if (this.selectedUser) {
                arr = arr.filter(function(r) { return r.bot_nick === this.selectedUser; }.bind(this));
            }
            arr.sort(function(a, b) {
                var av = searchSortValue(a, col), bv = searchSortValue(b, col);
                if (av == null) av = '';
                if (bv == null) bv = '';
                if (typeof av === 'number' && typeof bv === 'number') {
                    return dir === 'asc' ? av - bv : bv - av;
                }
                av = String(av).toLowerCase(); bv = String(bv).toLowerCase();
                var cmp = av < bv ? -1 : av > bv ? 1 : 0;
                return dir === 'asc' ? cmp : -cmp;
            });
            return arr.slice(0, this._searchDisplayLimit).map(function(r) { return normalizeSearchRow(r); });
        },

        loadMoreResults() {
            this._searchDisplayLimit += 200;
        },

        canDownload(row) {
            // Downloadable = we know whom to ask and which pack. Live search
            // rows signal this via `parsed`; index rows have no such field,
            // so check the actual prerequisites.
            return !!(row.bot_nick && row.pack_number != null);
        },

        downloadPack(row) {
            const key = (row.server_id || this.activeServer) + ':' + (row.bot_nick || '') + ':' + (row.pack_number || '');
            this._downloadingKeys = Object.assign({}, this._downloadingKeys, { [key]: 'queuing' });
            // Parse human-readable filesize (e.g. "6.1G", "204M") to bytes
            var filesizeBytes = 0;
            if (typeof row.filesize === 'number') {
                filesizeBytes = row.filesize;
            } else if (typeof row.filesize === 'string') {
                var match = row.filesize.match(/^([\d.]+)\s*([KMGTP]?)i?[Bb]?$/i);
                if (match) {
                    var val = parseFloat(match[1]);
                    var unit = (match[2] || '').toUpperCase();
                    var multipliers = { '': 1, 'K': 1024, 'M': 1024*1024, 'G': 1024*1024*1024, 'T': 1024*1024*1024*1024 };
                    filesizeBytes = Math.round(val * (multipliers[unit] || 1));
                }
            }
            api.requestDownload({
                server_id: row.server_id || this.activeServer,
                channel: row.channel || this.activeChannel || '',
                bot_nick: row.bot_nick,
                pack_number: row.pack_number,
                filename: row.filename || '',
                filesize: filesizeBytes,
                stats_only: this.statsOnlyDefault,
            }).then(() => {
                this._downloadingKeys = Object.assign({}, this._downloadingKeys, { [key]: 'queued' });
                this.loadDownloads();
                // Reset button label after 3 seconds
                setTimeout(() => {
                    const updated = Object.assign({}, this._downloadingKeys);
                    delete updated[key];
                    this._downloadingKeys = updated;
                }, 3000);
            }).catch((e) => {
                console.error('download request error', e);
                alert('Queuing the download failed: ' + (e.message || e));
                const updated = Object.assign({}, this._downloadingKeys);
                delete updated[key];
                this._downloadingKeys = updated;
            });
        },

        downloadPackLabel(row) {
            const key = (row.server_id || this.activeServer) + ':' + (row.bot_nick || '') + ':' + (row.pack_number || '');
            const state = this._downloadingKeys && this._downloadingKeys[key];
            if (state === 'queuing') return 'Queuing…';
            if (state === 'queued') return '✓ Queued';
            return 'Download';
        },

        isDownloadPending(row) {
            const key = (row.server_id || this.activeServer) + ':' + (row.bot_nick || '') + ':' + (row.pack_number || '');
            return !!(this._downloadingKeys && this._downloadingKeys[key]);
        },

        clearChannelMessages() {
            if (!this.activeServer || !this.activeChannel) return;
            const key = this.channelKey(this.activeServer, this.activeChannel);
            this.ircMessages = Object.assign({}, this.ircMessages, { [key]: [] });
            this._msgVersion++;
        },

        clearSpecificChannelMessages(serverId, channel) {
            if (!serverId || !channel) return;
            const key = this.channelKey(serverId, channel);
            this.ircMessages = Object.assign({}, this.ircMessages, { [key]: [] });
            this._msgVersion++;
        },

        clearServerMessages(serverId) {
            if (!serverId) return;
            this.serverMessages = Object.assign({}, this.serverMessages, { [serverId]: [] });
            this._msgVersion++;
        },

        clearSearchResults() {
            this.searchToken++;
            this.searchRunning = false;
            this._searchSince = null;
            this.searchBotWarning = null;
            this.searchResults = [];
            this._searchSel = {};
            this.searchQuery = '';
            this.selectedUser = null;
        },

        teachParser(result) {
            var rawLine = typeof result === 'string' ? result : result.raw_line;
            this.patternTrainer = {
                open: true,
                rawLine: rawLine,
                serverID: typeof result === 'object' ? result.server_id : null,
                channel: typeof result === 'object' ? result.channel : '',
                annotations: [],
                fieldPickerVisible: false,
                fieldPickerX: 0,
                fieldPickerY: 0,
                pendingStart: null,
                pendingEnd: null,
                patternName: '',
                previewRegex: '',
                saving: false,
                savedCount: null,
                error: '',
            };
        },

        closeTrainer() { this.patternTrainer.open = false; },

        trainerLineHtml() {
            const line = this.patternTrainer.rawLine;
            const runes = [...line];
            const anns = this.patternTrainer.annotations.slice()
                .sort((a, b) => a.start - b.start);
            let html = '';
            let pos = 0;
            for (const ann of anns) {
                if (ann.start > pos) {
                    html += escHtml(runes.slice(pos, ann.start).join(''));
                }
                html += `<span style="background:${ann.color};color:#fff;border-radius:3px;padding:0 2px" title="${ann.label}">${escHtml(runes.slice(ann.start, ann.end).join(''))}</span>`;
                pos = ann.end;
            }
            if (pos < runes.length) html += escHtml(runes.slice(pos).join(''));
            return html;
        },

        onTrainerMouseup($event) {
            const sel = window.getSelection();
            if (!sel || sel.isCollapsed) return;
            const container = $event.currentTarget;
            const range = sel.getRangeAt(0);
            // Calculate character offsets within container's text content
            const start = getCharOffset(container, range.startContainer, range.startOffset);
            const end   = getCharOffset(container, range.endContainer,   range.endOffset);
            if (end <= start) { sel.removeAllRanges(); return; }
            // Check for overlap with existing annotations
            const anns = this.patternTrainer.annotations;
            for (const ann of anns) {
                if (start < ann.end && end > ann.start) {
                    sel.removeAllRanges();
                    return; // overlaps existing annotation — ignore
                }
            }
            this.patternTrainer.pendingStart = start;
            this.patternTrainer.pendingEnd   = end;
            // Position field picker near the selection
            const rect = range.getBoundingClientRect();
            this.patternTrainer.fieldPickerX = rect.left + window.scrollX;
            this.patternTrainer.fieldPickerY = rect.bottom + window.scrollY + 6;
            this.patternTrainer.fieldPickerVisible = true;
            sel.removeAllRanges();
        },

        addTrainerAnnotation(field) {
            const f = this._trainerFields.find(x => x.field === field);
            if (!f) return;
            const { pendingStart: start, pendingEnd: end } = this.patternTrainer;
            if (start == null || end == null) return;
            this.patternTrainer.annotations.push({ start, end, field, label: f.label, color: f.color });
            this.patternTrainer.annotations.sort((a, b) => a.start - b.start);
            this.patternTrainer.fieldPickerVisible = false;
            this.patternTrainer.pendingStart = null;
            this.patternTrainer.pendingEnd   = null;
            this.patternTrainer.previewRegex = '';
            this.patternTrainer.savedCount   = null;
            this.patternTrainer.error        = '';
        },

        removeTrainerAnnotation(idx) {
            this.patternTrainer.annotations.splice(idx, 1);
            this.patternTrainer.previewRegex = '';
            this.patternTrainer.savedCount   = null;
        },

        async previewTrainerPattern() {
            const t = this.patternTrainer;
            if (!t.annotations.length) return;
            t.error = '';
            try {
                const res = await api.learnPattern({
                    raw_line: t.rawLine,
                    annotations: t.annotations.map(a => ({ start: a.start, end: a.end, field: a.field })),
                    name: t.patternName || 'custom',
                    preview: true,
                });
                if (res.error) { t.error = res.error; return; }
                t.previewRegex        = res.regex        || '';
            } catch (e) {
                t.error = 'Preview failed: ' + e.message;
            }
        },

        async saveTrainerPattern() {
            const t = this.patternTrainer;
            if (!t.annotations.length || !t.patternName.trim()) return;
            t.saving = true;
            t.error  = '';
            try {
                const res = await api.learnPattern({
                    raw_line: t.rawLine,
                    annotations: t.annotations.map(a => ({ start: a.start, end: a.end, field: a.field })),
                    name: t.patternName.trim(),
                    preview: false,
                    server_id: t.serverID || null,
                    channel: t.channel || '',
                });
                if (res.error) { t.error = res.error; return; }
                t.savedCount    = res.newly_parsed ?? 0;
                t.previewRegex  = res.regex        || t.previewRegex;
                // Refresh search results so newly-parsed rows appear
                if (this.searchQuery) {
                    const res2 = await api.getAllSearchResults(this.searchQuery, this._searchSince);
                    if (Array.isArray(res2) && res2.length > 0) this.searchResults = res2;
                }
            } catch (e) {
                t.error = 'Save failed: ' + e.message;
            } finally {
                t.saving = false;
            }
        },

        // --- Downloads ---

        dlSortBy(col) { this._sortToggle(this.dlSort, col); },
        dlSortIndicator(col) { return this._sortArrow(this.dlSort, col); },

        dlSortValue(dl, col) {
            if (col === 'created_at') return Date.parse(dl.created_at) || 0;
            if (col === 'filesize') return dl.filesize || dl.total_size || 0;
            if (col === 'progress') return this.downloadProgress(dl);
            if (col === 'speed') {
                if (dl.status === 'downloading') return dl.speed || 0;
                if (dl.status === 'completed') return dl.average_speed || 0;
                return 0;
            }
            return dl[col] == null ? '' : dl[col];
        },

        filteredDownloads() {
            var arr = this.downloads;
            if (this.downloadFilter === 'failed') {
                // All rows that need attention; a waiting one is listed but not clearable.
                arr = arr.filter(d => d.status === 'failed' || d.status === 'needs_action' || d.status === 'conflict');
            } else if (this.downloadFilter === 'downloading') {
                arr = arr.filter(d => d.status === 'downloading' || d.status === 'processing');
            } else if (this.downloadFilter !== 'all') {
                arr = arr.filter(d => d.status === this.downloadFilter);
            }
            var q = this.downloadSearch.trim().toLowerCase();
            if (q) {
                arr = arr.filter(d =>
                    (d.filename || '').toLowerCase().includes(q) ||
                    (d.bot_nick || '').toLowerCase().includes(q)
                );
            }
            return arr;
        },

        // ponytail: sort split from filteredDownloads so the x-if/toggle callers
        // that only need membership don't pay the n log n sort each render
        sortedDownloads() {
            var arr = this.filteredDownloads();
            var col = this.dlSort.col;
            var dir = this.dlSort.dir;
            arr = arr.slice().sort((a, b) => {
                var av = this.dlSortValue(a, col);
                var bv = this.dlSortValue(b, col);
                var cmp;
                if (typeof av === 'number' && typeof bv === 'number') {
                    cmp = av - bv;
                } else {
                    av = String(av).toLowerCase();
                    bv = String(bv).toLowerCase();
                    cmp = av < bv ? -1 : av > bv ? 1 : 0;
                }
                return dir === 'asc' ? cmp : -cmp;
            });
            return arr;
        },

        async loadDownloads() {
            try {
                const res = await api.getDownloads();
                this.downloads = Array.isArray(res) ? res : [];
            } catch (e) {
                console.error('loadDownloads error', e);
            }
            this._closeStaleConflict();
            this.loadDownloadTargets();
            this._predictDownloadTargets();
        },

        async loadDownloadTargets() {
            if (this._dlTargetsLoaded) return;
            this._dlTargetsLoaded = true;
            try {
                const res = await api.getDownloadTargets();
                this.downloadTargets = Array.isArray(res) ? res : [];
            } catch (e) {
                console.error('loadDownloadTargets error', e);
                this._dlTargetsLoaded = false;
            }
        },

        // Predicts the "Auto" target path for queued/downloading/processing rows,
        // via one /library/preview call per loadDownloads() (not per WS tick).
        async _ensureMediaRoot() {
            if (this._dlMediaRootLoaded) return;
            this._dlMediaRootLoaded = true;
            const cfg = await api.getLibrary().catch(() => null);
            this._dlMediaRoot = (cfg && cfg.media_root) || '';
        },

        async _predictDownloadTargets() {
            const names = this.downloads
                .filter(d => ['queued', 'downloading', 'processing'].includes(d.status) && d.filename)
                .map(d => d.filename);
            if (!names.length) { this._dlPredicted = {}; this._dlPredictedFull = {}; return; }
            try {
                await this._ensureMediaRoot();
                const res = await api.previewLibrary(names);
                const map = {};
                const fullMap = {};
                (Array.isArray(res) ? res : []).forEach(r => {
                    if (!r.path) return;
                    fullMap[r.filename] = r.path;
                    let p = r.path;
                    if (this._dlMediaRoot && p.startsWith(this._dlMediaRoot)) {
                        p = p.slice(this._dlMediaRoot.length).replace(/^[\/\\]+/, '');
                    }
                    map[r.filename] = p;
                });
                this._dlPredicted = map;
                this._dlPredictedFull = fullMap;
            } catch (e) {
                console.error('previewLibrary error', e);
            }
        },

        dlAutoLabel(dl) {
            const p = dl.filename && this._dlPredicted[dl.filename];
            return p ? 'Auto → ' + p : 'Auto';
        },

        cancelDownload(id) {
            api.cancelDownload(id).catch(e => alert('Cancel failed: ' + e.message)).then(() => this.loadDownloads());
        },

        retryDownload(id) {
            api.retryDownload(id).catch(e => alert('Retry failed: ' + e.message)).then(() => this.loadDownloads());
        },

        // The file in the way, or '' if the row waits because a move failed.
        conflictPath(dl) {
            const m = dl.error_message || '';
            return m.startsWith('already exists: ') ? m.slice('already exists: '.length) : '';
        },

        openConflict(dl) {
            const path = this.conflictPath(dl);
            this.conflictDialog = { id: dl.id, name: dl.filename, path: path,
                remember: false, canRemember: false, busy: false, error: path ? '' : (dl.error_message || '') };
            const d = this.conflictDialog;
            if (this.isAdmin) {
                api.getSettings().then(s => {
                    if (Array.isArray(s.locked)) d.canRemember = !s.locked.includes('downloads.on_conflict');
                }).catch(console.error);
            }
            // The safe choice gets the focus.
            this.$nextTick(() => {
                const el = document.getElementById('conflict-keep-both');
                if (el) el.focus();
            });
        },

        // The "Decide…" button.
        decideConflict(dl) {
            this._conflictDismissed = false;
            this.openConflict(dl);
        },

        // Opens the dialog by itself: not after it was closed, not over another
        // dialog and not while someone is typing. The row and its badge remain.
        offerConflict(dl) {
            if (!dl || dl.status !== 'conflict' || this.conflictDialog || this._conflictDismissed || this._userBusy()) return;
            this.openConflict(dl);
        },

        _userBusy() {
            const el = document.activeElement;
            if (el && (el.isContentEditable || el.tagName === 'TEXTAREA' || el.tagName === 'SELECT' ||
                (el.tagName === 'INPUT' && !['checkbox', 'radio', 'button'].includes(el.type)))) return true;
            // The file viewer is a window without role="dialog".
            if (this.fmViewer) return true;
            return Array.from(document.querySelectorAll('[role="dialog"]')).some(x => x.getClientRects().length > 0);
        },

        closeConflict() {
            this.conflictDialog = null;
            this._conflictDismissed = true;
        },

        // Another tab may have decided or cancelled the row of the open dialog. Not
        // while our own request runs: that one moves the row on too.
        _closeStaleConflict() {
            const d = this.conflictDialog;
            if (d && !d.busy && !this.downloads.some(x => x.id === d.id && x.status === 'conflict')) this.conflictDialog = null;
        },

        async resolveConflict(action) {
            const d = this.conflictDialog;
            // Without a path there is no file to overwrite.
            if (!d || d.busy || (action === 'overwrite' && !(this.isAdmin && d.path))) return;
            d.busy = true;
            d.error = '';
            this._resolvingId = d.id;
            this._askedAgain = false;
            const remember = !!(this.isAdmin && d.canRemember && d.remember);
            const res = await api.resolveDownload(d.id, action, remember);
            d.busy = false;
            if (!res.ok && res.status !== 409) {
                const msg = res.data.error || ('Request failed (' + res.status + ')');
                if (this.conflictDialog === d) d.error = msg;
                // The dialog was closed meanwhile.
                else this._addError({ error_type: 'resolve_failed', message: d.name + ': ' + msg, timestamp: new Date().toISOString() });
                return;
            }
            // An open settings form must not save the old value back.
            if (res.ok && remember && this.systemForm) this.systemForm.downloads.on_conflict = action;
            if (this.conflictDialog === d) this.conflictDialog = null;
            await this.loadDownloads();
            if (!res.ok) return;
            // The same row may be back with a new question. If its event has arrived
            // but this list doesn't show it yet, the event's own reload offers it.
            const waiting = this.downloads.filter(x => x.status === 'conflict');
            const same = waiting.find(x => x.id === d.id);
            if (same || !this._askedAgain) this.offerConflict(same || waiting[0]);
        },

        cancelConflict(dl) {
            const kept = this.conflictPath(dl) ? ' The existing file is kept.' : ''; // a failed move has none
            if (!confirm('Cancel ' + dl.filename + ' and delete the downloaded file?' + kept)) return;
            this.cancelDownload(dl.id);
        },

        moveToFront(id) {
            api.moveDownload(id).then(() => this.loadDownloads()).catch(console.error);
        },

        toggleAutoExtract(dl, val) {
            dl.auto_extract = val;
            api.setAutoExtract(dl.id, val).catch(console.error);
        },

        setTarget(dl, dir) {
            dl.target_dir = dir;
            api.setDownloadTarget(dl.id, dir).catch(console.error);
        },

        // "Open in Files": jump to the folder holding this download (or where it will land)
        // and highlight the file if it's already there.
        async openDownloadInFiles(dl) {
            this.setView('files');

            let path = null, isFile = false;
            if (dl.status === 'conflict' && this.conflictPath(dl)) {
                path = this.conflictPath(dl); isFile = true; // the file that is already there
            } else if (dl.status === 'completed' && dl.destination_path) {
                path = dl.destination_path; isFile = true;
            } else if (dl.target_dir) {
                path = dl.target_dir; isFile = false;
            } else {
                // Predicted value is the destination *folder* (library.Preview), not a file path.
                const full = dl.filename && this._dlPredictedFull[dl.filename];
                if (full) { path = full; isFile = false; }
            }

            const hidden = path && /(^|\/)\.[^/]+(\/|$)/.test(path);
            let dir, highlight = null;
            if (!path || hidden) {
                await this.loadFileRoots();
                dir = this._downloadsFallbackRoot();
            } else if (isFile) {
                const idx = path.lastIndexOf('/');
                highlight = idx >= 0 ? path.slice(idx + 1) : path;
                dir = idx > 0 ? path.slice(0, idx) : '/';
            } else {
                dir = path;
            }
            if (!dir) return;

            const target = dir;
            const ok = await this._fmLoadWithWalkUp(dir);
            if (hidden) this.fileManagerError = 'File is still in the temporary folder.';
            if (ok && highlight && this.fileManagerDir === target) {
                this._fmHighlightEntry(highlight);
            }
        },

        // First root ending in "/Downloads", else the media root.
        _downloadsFallbackRoot() {
            const dr = this.fileRootsList.find(r => r.replace(/\/+$/, '').endsWith('/Downloads'));
            return dr || this._dlMediaRoot || '';
        },

        _fmParentOf(p) {
            if (!p || p === '/') return null;
            const trimmed = p.replace(/\/+$/, '');
            const idx = trimmed.lastIndexOf('/');
            if (idx < 0) return null;
            return idx === 0 ? '/' : trimmed.slice(0, idx);
        },

        async _fmLoadWithWalkUp(dir) {
            let cur = dir;
            while (cur) {
                if (await this.loadFileManager(cur)) return true;
                cur = this._fmParentOf(cur);
            }
            return false;
        },

        _fmHighlightEntry(name) {
            this.fileManagerHighlight = name;
            clearTimeout(this._fmHighlightTimer);
            this._fmHighlightTimer = setTimeout(() => { this.fileManagerHighlight = null; }, 3000);
            this.$nextTick(() => {
                const el = document.querySelector('[data-fm-name="' + CSS.escape(name) + '"]');
                if (el) el.scrollIntoView({ block: 'center' });
            });
        },

        downloadProgress(dl) {
            if (dl.status === 'completed' || dl.status === 'processing' || dl.status === 'conflict') return 100;
            // total_size/bytes_received only exist after a WS progress event;
            // API rows carry filesize/downloaded_bytes instead.
            var total = dl.total_size || dl.filesize;
            if (!total) return 0;
            var got = dl.bytes_received != null ? dl.bytes_received : (dl.downloaded_bytes || 0);
            return Math.round((got / total) * 100);
        },

        isArchive(filename) {
            if (!filename) return false;
            const lower = filename.toLowerCase();
            return ['.tar', '.tar.gz', '.tgz', '.tar.bz2', '.tbz2', '.tar.xz', '.txz', '.tar.zst']
                .some(ext => lower.endsWith(ext));
        },

        dlSpeedInfo(dl) {
            if (dl.status === 'downloading') return dl.speed ? formatSpeed(dl.speed) : '-';
            if (dl.status === 'processing') {
                var phaseText = { moving: 'Moving…', extracting: 'Extracting…' };
                return phaseText[dl.phase] || 'Finishing…';
            }
            if (dl.status === 'completed') {
                if (dl.error_message) {
                    return '⚠ ' + (dl.error_message.length > 40 ? dl.error_message.slice(0, 37) + '...' : dl.error_message);
                }
                return dl.average_speed ? formatSpeed(dl.average_speed) : '-';
            }
            if (dl.status === 'failed' || dl.status === 'needs_action' || dl.status === 'conflict') {
                var msg = dl.error_message || '';
                return msg.length > 40 ? msg.slice(0, 37) + '...' : (msg || '-');
            }
            return '-';
        },

        dlTimeInfo(dl) {
            if (dl.status === 'downloading') {
                return dl.speed ? formatETA(Math.max(0, (dl.filesize || dl.total_size || 0) - (dl.downloaded_bytes || dl.bytes_received || 0)), dl.speed) : '-';
            }
            if (dl.status === 'completed') {
                return formatDuration(dl.started_at, dl.completed_at);
            }
            var ts = dl.created_at;
            var rel = formatRelativeTime(ts);
            return rel || this.fmtDate(ts);
        },

        dlTimeTooltip(dl) {
            var parts = [];
            if (dl.created_at) parts.push('Added: ' + this.fmtDate(dl.created_at));
            if (dl.started_at) parts.push('Started: ' + this.fmtDate(dl.started_at));
            if (dl.completed_at) parts.push('Finished: ' + this.fmtDate(dl.completed_at));
            return parts.join('\n');
        },

        dlIsClearable(dl) {
            return dl.status === 'completed' || dl.status === 'failed' || dl.status === 'cancelled' || dl.status === 'needs_action';
        },

        toggleDlSelect(id) {
            var sel = Object.assign({}, this._dlSelected);
            if (sel[id]) { delete sel[id]; } else { sel[id] = true; }
            this._dlSelected = sel;
            this._dlSelectAll = this.filteredDownloads().filter(d => this.dlIsClearable(d)).every(d => sel[d.id]);
        },

        toggleDlSelectAll() {
            this._dlSelectAll = !this._dlSelectAll;
            var sel = {};
            if (this._dlSelectAll) {
                this.filteredDownloads().filter(d => this.dlIsClearable(d)).forEach(d => { sel[d.id] = true; });
            }
            this._dlSelected = sel;
        },

        dlSelectedCount() {
            return Object.keys(this._dlSelected).length;
        },

        dlCountByStatus(status) {
            if (status === 'failed') return this.downloads.filter(d => d.status === 'failed' || d.status === 'needs_action').length;
            return this.downloads.filter(d => d.status === status).length;
        },

        async dlClearByStatus(status) {
            if (this._dlConfirm !== 'status:' + status) {
                this._dlConfirm = 'status:' + status;
                clearTimeout(this._dlConfirmTimer);
                this._dlConfirmTimer = setTimeout(() => { this._dlConfirm = null; }, 3000);
                return;
            }
            this._dlConfirm = null;
            try {
                await api.clearDownloads(status);
                if (status === 'failed') await api.clearDownloads('needs_action');
                this._dlSelected = {};
                await this.loadDownloads();
            } catch (e) { console.error('clearDownloads error', e); alert('Clearing downloads failed: ' + (e.message || e)); }
        },

        async dlClearSelected() {
            if (this._dlConfirm !== 'selected') {
                this._dlConfirm = 'selected';
                clearTimeout(this._dlConfirmTimer);
                this._dlConfirmTimer = setTimeout(() => { this._dlConfirm = null; }, 3000);
                return;
            }
            this._dlConfirm = null;
            var ids = Object.keys(this._dlSelected).map(Number);
            if (ids.length === 0) return;
            try {
                await api.deleteDownloads(ids);
                this._dlSelected = {};
                this._dlSelectAll = false;
                await this.loadDownloads();
            } catch (e) { console.error('deleteDownloads error', e); }
        },

        fmtDate(isoString) {
            return formatDateCustom(isoString, this.dateFormat);
        },

        // --- WebSocket ---

        wsConnect() {
            if (this.ws && this.ws.readyState <= 1) return; // already connecting/open
            if (this.ws) {
                this.ws.close();
                this.ws = null;
            }
            const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
            const url = proto + '//' + location.host + (window.XIRC_PREFIX || '') + '/ws';
            // Not the first attempt: events were missed since the last one.
            const reconnect = this._wsTried;
            this._wsTried = true;
            let sock;
            try {
                sock = new WebSocket(url);
            } catch (e) {
                console.error('WebSocket create error', e);
                this._scheduleWsRetry();
                return;
            }
            this.ws = sock;

            sock.onopen = () => {
                if (!reconnect) return;
                this.loadDownloads();
                this.loadServersAndRealms(); // IRC status and channels
            };

            sock.onmessage = (ev) => {
                let data;
                try { data = JSON.parse(ev.data); } catch (e) { return; }
                this._handleWsEvent(data);
            };

            sock.onclose = () => {
                if (this.ws !== sock) return; // a replaced socket closing late
                this.ws = null;
                this._scheduleWsRetry();
            };

            sock.onerror = (e) => {
                console.error('WebSocket error', e);
            };
        },

        _scheduleWsRetry() {
            // Logged out: init() connects again after the next login.
            if (this.wsRetryTimer || !this.me) return;
            this.wsRetryTimer = setTimeout(() => {
                this.wsRetryTimer = null;
                if (this.me) this.wsConnect();
            }, 5000);
        },

        _handleWsEvent(data) {
            const type = data.type;

            if (type === 'irc_message') {
                this._noteBotReply(data);
                if (data.channel && data.channel !== '') {
                    const key = this.channelKey(data.server_id, data.channel);
                    const existing = this.ircMessages[key] || [];
                    const msgText = data.message || (data.data && data.data.message) || '';
                    const msgType = (data.data && data.data.type) || 'privmsg';
                    // Skip raw lines that produce no visible output (NAMES list, end of NAMES, topic-setter timestamp)
                    if (msgType === 'raw' && formatRawLine(msgText) === '') return;
                    const newMsg = {
                        nick: data.nick,
                        message: msgText,
                        timestamp: data.timestamp,
                        msg_type: msgType,
                    };
                    let msgs = existing.concat([newMsg]);
                    if (msgs.length > 500) msgs = msgs.slice(msgs.length - 500);
                    this.ircMessages = Object.assign({}, this.ircMessages, { [key]: msgs });
                    this._msgVersion++;
                    // Auto-scroll if this message is for the active channel
                    if (data.server_id === this.activeServer && data.channel === this.activeChannel) {
                        setTimeout(() => {
                            const el = document.querySelector('[x-ref="ircLog"]');
                            if (el) el.scrollTop = el.scrollHeight;
                        }, 0);
                    }
                    // Auto-scroll download pane if this is the download channel
                    if (data.server_id === this.activeServer && this.activeChannel) {
                        const dlChan = this._channelConfigs[this.channelKey(this.activeServer, this.activeChannel)];
                        if (dlChan && dlChan !== this.activeChannel && data.channel === dlChan) {
                            setTimeout(() => {
                                const el = document.querySelector('[x-ref="ircLogDownload"]');
                                if (el) el.scrollTop = el.scrollHeight;
                            }, 0);
                        }
                    }
                } else {
                    // Server-level message (no channel): buffer in serverMessages only
                    const sid = data.server_id;
                    const existing = this.serverMessages[sid] || [];
                    const newMsg = {
                        nick: data.nick,
                        message: data.message || (data.data && data.data.message) || '',
                        timestamp: data.timestamp,
                        msg_type: (data.data && data.data.type) || 'raw',
                    };
                    let msgs = existing.concat([newMsg]);
                    if (msgs.length > 500) msgs = msgs.slice(msgs.length - 500);
                    this.serverMessages = Object.assign({}, this.serverMessages, { [sid]: msgs });
                    this._msgVersion++;
                }
            } else if (type === 'download_progress') {
                const p = data.data;
                const dl = this.downloads.find(d => d.id === p.download_id);
                if (dl) {
                    dl.bytes_received = p.bytes_received;
                    dl.total_size = p.total_size;
                    dl.speed = p.speed;
                    // A late progress event must not pull a 'processing'/'completed'
                    // row back to 'downloading' — only a still-queued row flips.
                    if (dl.status === 'queued') {
                        dl.status = 'downloading';
                    }
                } else {
                    // Download started before our list was loaded — reload to pick it up
                    this.loadDownloads();
                }
            } else if (type === 'discovery') {
                const sid = data.server_id;
                if (sid in this.discovery) {
                    const cur = this.discovery[sid];
                    this.discovery = Object.assign({}, this.discovery, { [sid]: { channels: cur.channels, scan: data.data || {} } });
                }
                if (data.data && ['done', 'cancelled', 'aborted'].includes(data.data.state)) {
                    this.loadDiscoveryUnseen();
                    if (sid in this.discovery) {
                        this.loadDiscovery(sid).then(() => {
                            if (this.activeView === 'server' && this.activeServer === sid) {
                                return api.markDiscoverySeen(sid).then(() => this.loadDiscoveryUnseen());
                            }
                        }).catch(console.error);
                    }
                }
            } else if (type === 'download_status') {
                const sd = data.data || {};
                if (sd.status === 'processing') {
                    const dl = this.downloads.find(d => d.id === sd.download_id);
                    if (dl) {
                        dl.status = 'processing';
                        dl.phase = sd.phase;
                        this._closeStaleConflict();
                    } else {
                        this.loadDownloads();
                    }
                } else if (sd.status === 'completed' || sd.status === 'failed' || sd.status === 'cancelled' || sd.status === 'needs_action') {
                    this.loadDownloads();
                } else if (sd.status === 'conflict') {
                    if (sd.download_id === this._resolvingId) this._askedAgain = true;
                    this.loadDownloads().then(() => this.offerConflict(this.downloads.find(d => d.id === sd.download_id)));
                }
            } else if (type === 'realm_updated') {
                const d = data.data;
                if (d && d.field === 'download_channel' && d.value && data.channel) {
                    const key = this.channelKey(data.server_id, data.channel);
                    if (this._realmConfigs[key]) {
                        this._realmConfigs[key].download_channel = d.value;
                    }
                    this._channelConfigs[key] = d.value;
                    api.joinChannel(data.server_id, d.value).catch(() => {});
                }
            } else if (type === 'connection_status') {
                const d = data.data;
                const status = typeof d === 'string' ? d : d.status;
                this.ircStatus[data.server_id] = Object.assign({}, this.ircStatus[data.server_id] || {}, {
                    status: status,
                    connected_at: d.connected_at || (this.ircStatus[data.server_id] || {}).connected_at,
                    reconnect_count: d.reconnect_count !== undefined ? d.reconnect_count : (this.ircStatus[data.server_id] || {}).reconnect_count,
                    lag_ms: d.lag_ms !== undefined ? d.lag_ms : (this.ircStatus[data.server_id] || {}).lag_ms,
                    retrying: !!d.retrying,
                });
            } else if (type === 'error_event') {
                this._addError(data.data || data);
            } else if (type === 'notification') {
                // Engine warnings (failed extraction, low disk space, …) carry no timestamp.
                const d = data.data || {};
                this._addError({ error_type: d.severity, message: d.message,
                    timestamp: data.timestamp || new Date().toISOString() });
            } else if (type === 'search_result') {
                // Real-time push from parser — immediately refresh results if search is running
                const d = data.data;
                if (d && d.parsed && (d.search_query === this.searchQuery || d.search_query === this.realmSearchQuery) && this.searchRunning && this._searchSince) {
                    // Use channel-scoped fetch for channel search, global for global search
                    var refreshPromise;
                    if (this.activeServer && this.activeChannel) {
                        refreshPromise = api.getSearchResults(this.realmSearchQuery, this.activeServer, this.activeChannel);
                    } else {
                        refreshPromise = api.getAllSearchResults(this.searchQuery, this._searchSince);
                    }
                    refreshPromise.then((res) => {
                        if (Array.isArray(res) && res.length > 0) this.searchResults = res;
                    }).catch(() => {});
                }
            } else if (type === 'search_bot_detected') {
                // Auto-detection saved a search bot — update local realm config
                const d = data.data;
                if (d && d.realm_id && d.bot_nick) {
                    // Update _realmConfigs
                    for (const key in this._realmConfigs) {
                        if (this._realmConfigs[key].id === parseInt(d.realm_id)) {
                            this._realmConfigs[key].search_bot = d.bot_nick;
                            break;
                        }
                    }
                    // Refresh settings if viewing realms
                    if (this.settingsServerId) {
                        this.loadSettingsRealms(this.settingsServerId);
                    }
                }
            } else if (type === 'file_extract') {
                const d = data.data || {};
                const errs = Object.assign({}, this.fileManagerErrors);
                delete errs[d.name];
                if (!d.ok) errs[d.name] = 'Extract failed: ' + d.error;
                if (this.fileManagerDir === d.dir) {
                    this.loadFileManager(d.dir).then(() => {
                        this.fileManagerErrors = errs;
                        if (d.ok) this._fmHighlightEntry(d.target.split('/').pop());
                    });
                } else if (!d.ok) {
                    this._addError({ error_type: 'extract_failed', message: 'Extract failed: ' + d.name + ': ' + d.error, timestamp: data.timestamp });
                }
            } else if (type === 'capabilities') {
                this.caps = data.data;
            }
        },

        // --- Dir picker ---

        async openDirPicker(currentPath, callback) {
            this.dirPickerCallback = callback;
            this.dirPickerOpen = true;
            await this.browseDir(currentPath || '/');
        },

        async browseDir(path) {
            try {
                const res = await api.browseDir(path);
                this.dirPickerPath = res.path;
                this.dirPickerEntries = res.entries || [];
            } catch(e) {
                console.error('browseDir', e);
            }
        },

        async browseDirUp() {
            const parent = this.dirPickerPath.split('/').slice(0, -1).join('/') || '/';
            await this.browseDir(parent);
        },

        selectDir() {
            if (this.dirPickerCallback) {
                this.dirPickerCallback(this.dirPickerPath);
            }
            this.dirPickerOpen = false;
            this.dirPickerCallback = null;
        },

        cancelDirPicker() {
            this.dirPickerOpen = false;
            this.dirPickerCallback = null;
        },

        // --- File manager ---

        async loadFileRoots() {
            try {
                const res = await api.fileRoots();
                this.fileRootsList = (res && res.roots) || [];
            } catch (e) {
                console.error('loadFileRoots error', e);
            }
            await this._ensureMediaRoot();
        },

        // Label a destination root relative to the media root, when it's inside it.
        fileRootLabel(root) {
            const mr = this._dlMediaRoot;
            if (mr && root.indexOf(mr) === 0) {
                const rel = root.slice(mr.length).replace(/^[\/\\]+/, '');
                if (rel) return rel;
            }
            return root;
        },

        async loadFileManager(dir) {
            this.fileManagerDir = dir;
            this.fileManagerLoading = true;
            this.fileManagerError = '';
            this.fileManagerErrors = {};
            this.fileManagerFilter = '';
            this.fileManagerSelected = {};
            this.fileManagerSelectAll = false;
            this.fileManagerRename = { name: null, value: '' };
            this.fmCancelNewFolder();
            this.fileManagerDragOverPath = null;
            try {
                const res = await api.listFiles(dir);
                this.fileManagerEntries = (res && res.entries) || [];
                this.fileManagerRoot = (res && res.root) || dir;
                this.fileManagerParent = (res && res.parent) || '';
                this.fileManagerDir = (res && res.dir) || dir;
                return true;
            } catch(e) {
                console.error('loadFileManager', e);
                this.fileManagerError = e.message || String(e);
                return false;
            } finally {
                this.fileManagerLoading = false;
            }
        },

        fmJoin(dir, name) {
            return dir.replace(/\/+$/, '') + '/' + name;
        },

        // Breadcrumb segments from the destination root down to the current dir.
        fmBreadcrumb() {
            var root = this.fileManagerRoot || this.fileManagerDir || '';
            var dir = this.fileManagerDir || '';
            var crumbs = [{ name: root, path: root }];
            if (dir && dir !== root && dir.indexOf(root) === 0) {
                var rest = dir.slice(root.length).replace(/^\/+/, '');
                var acc = root;
                if (rest) {
                    rest.split('/').forEach(p => {
                        if (!p) return;
                        acc = this.fmJoin(acc, p);
                        crumbs.push({ name: p, path: acc });
                    });
                }
            }
            return crumbs;
        },

        fmOpenFolder(entry) {
            if (!entry.is_dir) return;
            this.loadFileManager(this.fmJoin(this.fileManagerDir, entry.name));
        },

        fmRawUrl(entry, download) {
            return api.rawFileUrl(this.fmJoin(this.fileManagerDir, entry.name), download);
        },

        // Confirms before a new file replaces a viewer with unsaved edits.
        _fmDiscardOk() {
            return !this.fmTextDirty() || confirm('Discard unsaved changes to ' + this.fmViewer.name + '?');
        },

        fmOpenFile(entry) {
            if (entry.is_dir) return this.fmOpenFolder(entry);
            var kind = fmViewKind(entry.name);
            if (!kind) {
                if (this.fmIsText(entry)) return this.fmOpenText(entry);
                window.location.href = this.fmRawUrl(entry, true);
                return;
            }
            if (!this._fmDiscardOk()) return;
            // Initial size comes from CSS (min(960px, 90vw) × min(640px, 85vh)); centre it.
            var w = Math.min(960, window.innerWidth * 0.9), h = Math.min(640, window.innerHeight * 0.85);
            this.fmViewer = { name: entry.name, url: this.fmRawUrl(entry, false), download: this.fmRawUrl(entry, true), kind: kind, error: false,
                x: Math.round((window.innerWidth - w) / 2), y: Math.round((window.innerHeight - h) / 2), max: false };
        },

        fmCloseViewer() {
            if (this.fmTextDirty() && !confirm('Discard unsaved changes to ' + this.fmViewer.name + '?')) return;
            this.fmViewer = null; this._fmDrag = null;
        },

        fmIsText(entry) {
            return !entry.is_dir && !fmViewKind(entry.name) && FM_BINARY_CATEGORIES.indexOf(fmCategory(entry)) === -1;
        },

        // Opens a text file in the viewer window; binaries (415) download instead.
        async fmOpenText(entry) {
            if (!this._fmDiscardOk()) return;
            const prev = this.fmViewer;
            const path = this.fmJoin(this.fileManagerDir, entry.name);
            const res = await api.getTextFile(path, '', 0);
            if (this.fmViewer !== prev) return; // another open/close happened during the fetch
            if (res.status === 415) { window.location.href = this.fmRawUrl(entry, true); return; }
            if (!res.ok) { this.fileManagerError = res.data.error || ('Cannot open ' + entry.name); return; }
            var w = Math.min(960, window.innerWidth * 0.9), h = Math.min(640, window.innerHeight * 0.85);
            this.fmViewer = { name: entry.name, kind: 'text', path: path, download: this.fmRawUrl(entry, true), error: false,
                x: Math.round((window.innerWidth - w) / 2), y: Math.round((window.innerHeight - h) / 2), max: false,
                cursor: '1:1', msg: '', busy: false };
            this._fmTextLoaded(this.fmViewer, res.data);
        },

        _fmTextLoaded(v, d) {
            Object.assign(v, { text: d.text, orig: d.text, enc: d.encoding, bom: d.bom, eol: d.eol,
                editable: d.editable, mtime: d.mtime, size: d.size, start: d.offset,
                end: d.next_offset === -1 ? d.size : d.next_offset, next: d.next_offset, msg: '' });
        },

        fmTextDirty() {
            return !!(this.fmViewer && this.fmViewer.kind === 'text' && this.fmViewer.text !== this.fmViewer.orig);
        },

        async fmReloadText(enc) {
            const v = this.fmViewer;
            const res = await api.getTextFile(v.path, enc || v.enc, 0);
            if (this.fmViewer !== v) return false;
            if (!res.ok) { v.msg = res.data.error || 'Reload failed'; return false; }
            this._fmTextLoaded(v, res.data);
            return true;
        },

        fmReloadClick() {
            if (this.fmViewer && this.fmViewer.busy) return;
            if (!this.fmTextDirty() || confirm('Discard your unsaved changes?')) this.fmReloadText();
        },

        async fmChangeEncoding(ev) {
            const v = this.fmViewer, enc = ev.target.value;
            if (v.busy) { ev.target.value = v.enc; return; }
            if (this.fmTextDirty() && !confirm('Discard your unsaved changes and reload as ' + enc + '?')) { ev.target.value = v.enc; return; }
            if (!(await this.fmReloadText(enc)) && this.fmViewer === v) ev.target.value = v.enc;
        },

        // Read-only paging for large files: append the next window, or jump to the last one.
        async fmTextMore(toEnd) {
            const v = this.fmViewer;
            if (!v || v.busy) return;
            v.busy = true;
            try {
                const res = await api.getTextFile(v.path, v.enc, toEnd ? -1 : v.next);
                if (this.fmViewer !== v) return;
                if (!res.ok) { v.msg = res.data.error || 'Load failed'; return; }
                const d = res.data;
                if (toEnd) { v.text = d.text; v.start = d.offset; } else { v.text += d.text; }
                v.orig = v.text;
                v.next = d.next_offset;
                v.end = d.next_offset === -1 ? d.size : d.next_offset;
            } finally {
                v.busy = false;
            }
        },

        // `inner` = recursive forced call: the outer call already owns v.busy.
        async fmSaveText(force, inner) {
            const v = this.fmViewer;
            if (!v || v.kind !== 'text' || !v.editable || !this.isAdmin || (v.busy && !inner)) return;
            v.busy = true;
            v.msg = '';
            const text = v.text;
            try {
                const res = await api.saveTextFile({ path: v.path, text, encoding: v.enc, bom: v.bom, eol: v.eol,
                    expected_mtime: v.mtime, expected_size: v.size, force: !!force });
                if (res.ok) {
                    v.mtime = res.data.mtime; v.size = res.data.size; v.orig = text;
                    await this.loadFileManager(this.fileManagerDir);
                    return;
                }
                if (res.status === 409) {
                    if (confirm('The file changed on disk since you opened it.\n\nOK: overwrite it with your version\nCancel: keep editing')) {
                        return await this.fmSaveText(true, true);
                    }
                    if (confirm('Reload from disk and discard your edits?')) await this.fmReloadText();
                    return;
                }
                v.msg = res.data.error || ('Save failed (' + res.status + ')');
            } finally {
                if (!inner) v.busy = false;
            }
        },

        fmTextCursor(ev) {
            const before = ev.target.value.slice(0, ev.target.selectionStart);
            this.fmViewer.cursor = before.split('\n').length + ':' + (before.length - before.lastIndexOf('\n'));
        },

        // Title-bar dragging; the bar is kept on screen so the window can't be lost.
        fmDragStart(e) {
            if (!this.fmViewer || this.fmViewer.max || e.button !== 0 || e.target.closest('button, a')) return;
            this._fmDrag = { dx: e.clientX - this.fmViewer.x, dy: e.clientY - this.fmViewer.y };
            e.currentTarget.setPointerCapture(e.pointerId);
        },
        fmDragMove(e) {
            var d = this._fmDrag;
            if (!d || !this.fmViewer) return;
            this.fmViewer.x = Math.min(Math.max(e.clientX - d.dx, 80 - e.currentTarget.offsetWidth), window.innerWidth - 80);
            this.fmViewer.y = Math.min(Math.max(e.clientY - d.dy, 0), window.innerHeight - 40);
        },
        fmDragEnd() { this._fmDrag = null; },

        async fmStartExtract() {
            var d = this.fmExtractDialog;
            if (!d) return;
            this.fmExtractDialog = null;
            this.fileManagerError = '';
            try {
                await api.fileAction({ action: 'extract', dir: this.fileManagerDir, name: d.name, delete_archive: !!d.deleteArchive });
                this.fileManagerErrors = Object.assign({}, this.fileManagerErrors, { [d.name]: 'Extracting…' });
            } catch (e) {
                this.fileManagerError = e.message || String(e);
            }
        },

        fmSortBy(col) { this._sortToggle(this.fileManagerSort, col); },
        fmSortIndicator(col) { return this._sortArrow(this.fileManagerSort, col); },

        fmSizeLabel(entry) {
            var size = formatSize(entry.size || 0);
            if (entry.is_dir) return size + ' · ' + (entry.items || 0) + ' item' + (entry.items === 1 ? '' : 's');
            return size;
        },

        // Filtered + sorted rows, folders always first.
        fmDisplayEntries() {
            var filter = (this.fileManagerFilter || '').toLowerCase();
            var arr = this.fileManagerEntries.filter(e => !filter || e.name.toLowerCase().indexOf(filter) !== -1);
            var col = this.fileManagerSort.col;
            var dir = this.fileManagerSort.dir === 'asc' ? 1 : -1;
            arr = arr.slice().sort((a, b) => {
                if (a.is_dir !== b.is_dir) return a.is_dir ? -1 : 1;
                var av, bv;
                if (col === 'size') {
                    av = a.size || 0;
                    bv = b.size || 0;
                } else if (col === 'modified') {
                    av = a.modified || '';
                    bv = b.modified || '';
                } else {
                    av = (a.name || '').toLowerCase();
                    bv = (b.name || '').toLowerCase();
                }
                if (av < bv) return -1 * dir;
                if (av > bv) return 1 * dir;
                return 0;
            });
            return arr;
        },

        // --- Selection ---

        fmToggleSelect(name) {
            var sel = Object.assign({}, this.fileManagerSelected);
            if (sel[name]) { delete sel[name]; } else { sel[name] = true; }
            this.fileManagerSelected = sel;
            var rows = this.fmDisplayEntries();
            this.fileManagerSelectAll = rows.length > 0 && rows.every(e => sel[e.name]);
        },

        fmToggleSelectAll() {
            this.fileManagerSelectAll = !this.fileManagerSelectAll;
            var sel = {};
            if (this.fileManagerSelectAll) {
                this.fmDisplayEntries().forEach(e => { sel[e.name] = true; });
            }
            this.fileManagerSelected = sel;
        },

        fmSelectedNames() { return Object.keys(this.fileManagerSelected); },
        fmSelectedCount() { return Object.keys(this.fileManagerSelected).length; },

        // --- Move / delete / rename / mkdir ---

        async fmMove(names, destDir) {
            if (!destDir || !names.length) return;
            this.fileManagerError = '';
            this.fileManagerErrors = {};
            try {
                const res = await api.fileAction({ action: 'move', src_dir: this.fileManagerDir, names: names, dest_dir: destDir });
                if (res && res.errors && Object.keys(res.errors).length) this.fileManagerErrors = res.errors;
            } catch (e) {
                this.fileManagerError = 'Move failed: ' + (e.message || e);
            }
            this.fileManagerSelected = {};
            this.fileManagerSelectAll = false;
            await this.loadFileManager(this.fileManagerDir);
        },

        async fmDeleteNames(names) {
            if (!names.length) return;
            this.fileManagerError = '';
            this.fileManagerErrors = {};
            try {
                const res = await api.fileAction({ action: 'delete', dir: this.fileManagerDir, names: names });
                if (res && res.errors && Object.keys(res.errors).length) this.fileManagerErrors = res.errors;
            } catch (e) {
                this.fileManagerError = 'Delete failed: ' + (e.message || e);
            }
            this.fileManagerSelected = {};
            this.fileManagerSelectAll = false;
            await this.loadFileManager(this.fileManagerDir);
        },

        // Shared two-click "Confirm?" pattern (see _dlConfirm) keyed by 'selected' or 'row:<name>'.
        async fmConfirmDelete(key, doDelete) {
            if (this._fmConfirm !== key) {
                this._fmConfirm = key;
                clearTimeout(this._fmConfirmTimer);
                this._fmConfirmTimer = setTimeout(() => { this._fmConfirm = null; }, 3000);
                return;
            }
            this._fmConfirm = null;
            await doDelete();
        },

        fmStartRename(entry) {
            this.fileManagerRename = { name: entry.name, value: entry.name };
        },

        fmCancelRename() {
            this.fileManagerRename = { name: null, value: '' };
        },

        async fmSaveRename(entry) {
            var newName = (this.fileManagerRename.value || '').trim();
            this.fileManagerRename = { name: null, value: '' };
            if (!newName || newName === entry.name) return;
            this.fileManagerError = '';
            try {
                await api.fileAction({ action: 'rename', dir: this.fileManagerDir, name: entry.name, new_name: newName });
                await this.loadFileManager(this.fileManagerDir);
            } catch (e) {
                this.fileManagerError = 'Rename failed: ' + (e.message || e);
            }
        },

        // kind: 'folder' | 'file' — one inline name input serves both.
        fmStartNew(kind) {
            this.fileManagerNewFolderOpen = kind;
            this.fileManagerNewFolderName = '';
        },

        fmCancelNewFolder() {
            this.fileManagerNewFolderOpen = false;
            this.fileManagerNewFolderName = '';
        },

        async fmCreateNew() {
            var name = (this.fileManagerNewFolderName || '').trim();
            var isFile = this.fileManagerNewFolderOpen === 'file';
            if (!name) { this.fmCancelNewFolder(); return; }
            this.fileManagerError = '';
            try {
                await api.fileAction({ action: isFile ? 'newfile' : 'mkdir', dir: this.fileManagerDir, name: name });
                this.fmCancelNewFolder();
                await this.loadFileManager(this.fileManagerDir);
                if (isFile) await this.fmOpenText({ name: name, is_dir: false });
            } catch (e) {
                this.fileManagerError = (isFile ? 'Create file failed: ' : 'Create folder failed: ') + (e.message || e);
            }
        },

        // --- Drag & drop ---

        fmDragStart(ev, entry) {
            var names = this.fileManagerSelected[entry.name] ? this.fmSelectedNames() : [entry.name];
            this._fmDragNames = names;
            ev.dataTransfer.effectAllowed = 'move';
            ev.dataTransfer.setData('text/plain', names.join(','));
        },

        fmDragOverTarget(ev, path) {
            if (!this._fmDragNames || !this._fmDragNames.length) return;
            ev.preventDefault();
            this.fileManagerDragOverPath = path;
        },

        fmDragLeaveTarget(path) {
            if (this.fileManagerDragOverPath === path) this.fileManagerDragOverPath = null;
        },

        async fmDropTarget(ev, path) {
            ev.preventDefault();
            this.fileManagerDragOverPath = null;
            var names = this._fmDragNames || [];
            this._fmDragNames = null;
            if (!names.length || !path) return;
            if (path === this.fileManagerDir) return; // dropping into the folder it's already in
            var base = path.split('/').pop();
            if (names.indexOf(base) !== -1 && path === this.fmJoin(this.fileManagerDir, base)) return; // folder onto itself
            await this.fmMove(names, path);
        },

        // --- Stats ---

        async loadStats() {
            this.statsLoading = true;
            try {
                const [summary, history] = await Promise.all([
                    api.getDownloadStats(),
                    api.getDownloadHistory(0, 50),
                ]);
                this.statsSummary = summary;
                this.statsHistory = Array.isArray(history) ? history : [];
                this.statsHistoryOffset = 50;
            } catch(e) {
                console.error('loadStats', e);
            } finally {
                this.statsLoading = false;
            }
            api.getIndexStatsDetail()
                .then(d => { this.indexDetail = d; })
                .catch(e => { console.error('loadIndexStatsDetail', e); });
        },

        async loadMoreHistory() {
            try {
                const more = await api.getDownloadHistory(this.statsHistoryOffset, 50);
                if (more && more.length > 0) {
                    this.statsHistory = this.statsHistory.concat(more);
                    this.statsHistoryOffset += more.length;
                }
            } catch(e) {
                console.error('loadMoreHistory', e);
            }
        },

        // --- Errors ---

        async loadErrors() {
            try {
                const errs = await api.getErrors(100);
                this.errors = Array.isArray(errs) ? errs : [];
            } catch(e) {
                console.error('loadErrors', e);
            }
        },

        _addError(entry) {
            this.errors.unshift(entry);
            if (this.errors.length > 200) this.errors.pop();
            this.unreadErrors++;
        },

        clearErrors() {
            this.errors = [];
            this.unreadErrors = 0;
        },

        // --- Settings ---

        loadSettingsData() {
            return Promise.all([
                api.getServers().then(r => { this.settingsServers = Array.isArray(r) ? r : []; }),
            ]);
        },

        loadSettingsChannels(serverId) {
            this.settingsServerId = serverId;
            return api.getRealms(serverId).then(r => { this.settingsChannels = Array.isArray(r) ? r : []; this.settingsRealms = this.settingsChannels; });
        },

        openServerForm(server) {
            // auth_password is write-only: blank keeps the stored password.
            this.serverForm = server
                ? Object.assign({ auth_method: 'none', discovery_mode: 'normal', discovery_on_connect: false }, server, { auth_password: '' })
                : { id: null, name: '', host: '', port: 6667, nickname: '', ssl: false, tls_verify: true, auto_connect: false, enabled: true, auth_method: 'none', auth_password: '', discovery_mode: 'normal', discovery_on_connect: false };
            this.authPwVisible = false;
            this.nickReg = { open: false, email: '', busy: false, msg: '', ok: false };
            this.showServerForm = true;
        },

        generateAuthPassword() {
            this.serverForm.auth_password = genPassword();
            this.authPwVisible = true;
        },

        async toggleAuthPassword() {
            if (!this.authPwVisible && this.serverForm.id && !this.serverForm.auth_password) {
                try {
                    const r = await api.getAuthPassword(this.serverForm.id);
                    this.serverForm.auth_password = r.auth_password || '';
                } catch (e) { console.error('getAuthPassword', e); }
            }
            this.authPwVisible = !this.authPwVisible;
        },

        async registerNick() {
            const f = this.serverForm;
            this.nickReg.busy = true;
            this.nickReg.msg = '';
            try {
                const r = await api.registerNick(f.id, f.auth_password, this.nickReg.email.trim());
                if (!f.auth_method || f.auth_method === 'none') f.auth_method = r.auth_method || 'nickserv';
                this.nickReg.ok = true;
                this.nickReg.msg = 'REGISTER sent and password saved. Check the NickServ chat tab for the reply.';
            } catch (e) {
                this.nickReg.ok = false;
                this.nickReg.msg = 'Register failed: ' + (e.message || e);
            } finally {
                this.nickReg.busy = false;
            }
        },

        saveServer() {
            const p = this.serverForm.id
                ? api.updateServer(this.serverForm.id, this.serverForm)
                : api.createServer(this.serverForm);
            return p.then(() => {
                this.showServerForm = false;
                // Sidebar list comes from loadServersAndRealms, not the settings list.
                return Promise.all([this.loadSettingsData(), this.loadServersAndRealms()]);
            }).catch(console.error);
        },

        deleteServer(id) {
            if (!confirm('Delete server?')) return;
            return api.deleteServer(id).then(() => Promise.all([this.loadSettingsData(), this.loadServersAndRealms()]))
                .catch(e => alert('Delete failed: ' + e.message));
        },

        openChannelForm(channel) {
            this.channelForm = channel
                ? Object.assign({}, channel)
                : { id: null, server_id: this.settingsServerId, name: '', search_command: '', download_channel: '', search_bot: '', search_timeout: 10, auto_join: true, enabled: true };
            this.showChannelForm = true;
        },

        saveChannel() {
            const p = this.channelForm.id
                ? api.updateRealm(this.channelForm.id, this.channelForm)
                : api.createRealm(this.channelForm);
            return p.then(async () => {
                this.showChannelForm = false;
                await this.loadSettingsChannels(this.settingsServerId);
                // Refresh the nav channel list from IRC status
                try {
                    const res = await api.getIRCStatus();
                    const statuses = Array.isArray(res) ? res : [];
                    const statusMap = {};
                    for (const s of statuses) {
                        statusMap[s.server_id] = s;
                    }
                    this.servers = this.servers.map(srv => {
                        const st = statusMap[srv.id];
                        return Object.assign({}, srv, {
                            channels: (st && st.channels) ? st.channels : (srv.channels || []),
                        });
                    });
                } catch (e) {
                    console.error('refreshIRCStatus after saveChannel', e);
                }
            }).catch(console.error);
        },

        deleteChannel(id) {
            if (!confirm('Delete channel?')) return;
            return api.deleteRealm(id).then(() => this.loadSettingsChannels(this.settingsServerId)).catch(console.error);
        },

        loadSettingsRealms(serverId) {
            this.settingsServerId = serverId;
            return api.getRealms(serverId).then(r => { this.settingsRealms = Array.isArray(r) ? r : []; });
        },

        openRealmForm(realm) {
            this.pendingDiscoveredId = null;
            this.realmForm = realm
                ? Object.assign({}, realm)
                : { id: null, server_id: this.settingsServerId, name: '', display_name: '', key: '', search_command: '', download_channel: '', search_bot: '', search_timeout: 10, auto_join: true, enabled: true, dcc_ssl: '', index_expiry_days: 30 };
            if (this.realmForm.dcc_ssl == null) this.realmForm.dcc_ssl = '';
            this.showRealmForm = true;
            if (!this.patternSettingsList.length) {
                api.getParsePatterns().then(r => { this.patternSettingsList = Array.isArray(r) ? r : []; }).catch(() => {});
            }
        },

        formatIrcMessage(text) {
            if (typeof ircColors !== 'undefined' && ircColors.toHtml) {
                return ircColors.toHtml(text);
            }
            return this.escapeHtml(text);
        },

        escapeHtml(str) {
            var div = document.createElement('div');
            div.textContent = str;
            return div.innerHTML;
        },

        saveRealm() {
            const p = this.realmForm.id
                ? api.updateRealm(this.realmForm.id, this.realmForm)
                : api.createRealm(this.realmForm);
            const discId = this.pendingDiscoveredId;
            return p.then(async () => {
                this.showRealmForm = false;
                this.pendingDiscoveredId = null;
                if (discId) {
                    api.markDiscoveredAdded(discId).then(() => this.loadDiscovery(this.settingsServerId)).catch(console.error);
                }
                await this.loadSettingsRealms(this.settingsServerId);
                // Re-load realm configs
                const realms = await api.getRealms(this.settingsServerId).catch(() => []);
                for (const r of (realms || [])) {
                    const key = this.channelKey(this.settingsServerId, r.name);
                    this._realmConfigs[key] = Object.assign({}, r, { server_id: this.settingsServerId });
                    this._channelConfigs[key] = r.download_channel || r.name;
                }
            }).catch(console.error);
        },

        deleteRealm(id) {
            if (!confirm('Delete realm?')) return;
            return api.deleteRealm(id).then(() => Promise.all([this.loadSettingsRealms(this.settingsServerId), this.loadServersAndRealms()])).catch(console.error);
        },

        // --- Library (auto-organize) settings ---

        async loadLibrarySettings() {
            try {
                const [cfg, kinds] = await Promise.all([api.getLibrary(), api.getLibraryKinds()]);
                this.library = cfg || { auto_organize: false, search_depth: 3, media_root: '', categories: [] };
                this.libraryKinds = kinds || {};
                this._libraryOriginal = JSON.stringify(this.library);
                this.libraryError = '';
                this.libraryNote = '';
            } catch (e) {
                console.error('loadLibrarySettings error', e);
            }
        },

        async saveLibrarySettings() {
            this.libraryError = '';
            try {
                const saved = await api.saveLibrary(this.library);
                this.library = saved;
                this._libraryOriginal = JSON.stringify(this.library);
                this.libraryNote = '';
                this.librarySaved = true;
                setTimeout(() => { this.librarySaved = false; }, 2000);
            } catch (e) {
                this.libraryError = e.message || 'Save failed';
            }
        },

        async detectLibrarySettings() {
            try {
                this.library = await api.detectLibrary();
                this.libraryNote = 'Proposal loaded — review and Save';
                this.libraryError = '';
            } catch (e) {
                console.error('detectLibrary error', e);
            }
        },

        reloadLibrarySettings() {
            if (this._libraryOriginal) this.library = JSON.parse(this._libraryOriginal);
            this.libraryNote = '';
            this.libraryError = '';
        },

        // --- System settings (admin) ---

        _systemToForm(s) {
            return {
                storage: { ...s.storage },
                downloads: { ...s.downloads },
                maintenance: { ...s.maintenance },
                auth: {
                    trusted_networks: (s.auth.trusted_networks || []).join(', '),
                    trusted_role: s.auth.trusted_role,
                    trusted_proxies: (s.auth.trusted_proxies || []).join(', '),
                    allowed_hosts: (s.auth.allowed_hosts || []).join(', '),
                },
                ui: { ...(s.ui || { help_default: 'first_time' }) },
                discovery: {
                    keywords: ((s.discovery || {}).keywords || []).join(', '),
                    normal_stay_seconds: (s.discovery || {}).normal_stay_seconds ?? 0,
                    aggressive_stay_minutes: ((s.discovery || {}).aggressive_stay_seconds ?? 1800) / 60,
                },
            };
        },
        _systemSplit(text) {
            return (text || '').split(',').map(s => s.trim()).filter(Boolean);
        },
        systemLocked(key) {
            return !!(this.systemSettings && this.systemSettings.locked && this.systemSettings.locked.includes(key));
        },
        systemEnvVar(key) {
            return 'XIRC_' + key.toUpperCase().replace('.', '_');
        },

        // Servers, IRC status (channels) and realm configs — used at startup
        // and after a config import.
        async loadServersAndRealms() {
            // Build locally and assign once at the end, so overlapping calls
            // can't interleave pushes into shared arrays.
            let servers = this.servers;
            try {
                const res = await api.getServers();
                servers = Array.isArray(res) ? res : [];
                for (const srv of servers) {
                    if (!(srv.id in this.expandedServers)) this.expandedServers[srv.id] = true;
                }
            } catch (e) {
                console.error('loadServers error', e);
            }

            // Load IRC status and merge channels into server objects
            try {
                const res = await api.getIRCStatus();
                const statuses = Array.isArray(res) ? res : [];
                const statusMap = {};
                for (const s of statuses) {
                    statusMap[s.server_id] = {
                        status: s.status,
                        channels: s.channels,
                        name: s.server_name,
                        connected_at: s.connected_at,
                        reconnect_count: s.reconnect_count,
                        lag_ms: s.lag_ms,
                        retrying: !!s.retrying,
                    };
                }
                this.ircStatus = statusMap;
                servers = servers.map(srv => {
                    const st = statusMap[srv.id];
                    return Object.assign({}, srv, {
                        channels: (st && st.channels) ? st.channels : (srv.channels || []),
                    });
                });
            } catch (e) {
                console.error('loadIRCStatus error', e);
            }

            // Load realm configs (for download_channel and display name mapping)
            const realmList = [], channelConfigs = {}, realmConfigs = {};
            for (const srv of servers) {
                const realms = await api.getRealms(srv.id).catch(() => []);
                for (const r of (realms || [])) {
                    realmList.push(Object.assign({}, r, { server_id: srv.id }));
                    const key = this.channelKey(srv.id, r.name);
                    channelConfigs[key] = r.download_channel || r.name;
                    realmConfigs[key] = Object.assign({}, r, { server_id: srv.id });
                }
            }
            this.servers = servers;
            this.realms = realmList;
            Object.assign(this._channelConfigs, channelConfigs);
            this._realmConfigs = realmConfigs; // replace, so deleted realms leave the sidebar
        },

        async loadSystemSettings() {
            this.systemError = '';
            try {
                this.systemSettings = await api.getSettings();
                this.systemForm = this._systemToForm(this.systemSettings.settings);
            } catch (e) {
                this.systemError = e.message || 'Failed to load settings';
            }
        },

        async saveSystemSettings() {
            this.systemError = '';
            // x-model.number leaves an emptied/invalid field as a string.
            for (const [sec, key] of [['downloads', 'max_concurrent'], ['maintenance', 'search_result_retention_days'],
                ['maintenance', 'index_max_files'], ['maintenance', 'interval_hours'], ['maintenance', 'index_expiry_interval_hours'],
                ['discovery', 'normal_stay_seconds'], ['discovery', 'aggressive_stay_minutes']]) {
                if (typeof this.systemForm[sec][key] !== 'number') {
                    this.systemError = sec + '.' + key + ' must be a number';
                    return;
                }
            }
            const networks = this._systemSplit(this.systemForm.auth.trusted_networks);
            const proxies = this._systemSplit(this.systemForm.auth.trusted_proxies);
            const hosts = this._systemSplit(this.systemForm.auth.allowed_hosts);
            if (this.me && this.me.via === 'network') {
                const cur = this.systemSettings.settings.auth;
                const same = (a, b) => JSON.stringify([...a].sort()) === JSON.stringify([...(b || [])].sort());
                const changed = networks.length === 0 || !same(networks, cur.trusted_networks)
                    || !same(proxies, cur.trusted_proxies) || !same(hosts, cur.allowed_hosts)
                    || this.systemForm.auth.trusted_role !== cur.trusted_role;
                if (changed && !confirm("You're signed in through a trusted network. After saving you may need to log in with a user account. Continue?")) {
                    return;
                }
            }
            const payload = {
                storage: { ...this.systemForm.storage },
                downloads: { ...this.systemForm.downloads },
                maintenance: { ...this.systemForm.maintenance },
                auth: {
                    trusted_networks: networks,
                    trusted_role: this.systemForm.auth.trusted_role,
                    trusted_proxies: proxies,
                    allowed_hosts: hosts,
                },
                ui: { ...this.systemForm.ui },
                discovery: {
                    keywords: this._systemSplit(this.systemForm.discovery.keywords),
                    normal_stay_seconds: this.systemForm.discovery.normal_stay_seconds,
                    aggressive_stay_seconds: Math.round(this.systemForm.discovery.aggressive_stay_minutes * 60),
                },
            };
            try {
                this.systemSettings = await api.saveSettings(payload);
                this.systemForm = this._systemToForm(this.systemSettings.settings);
                if (this.me) this.me.help_default = this.systemSettings.settings.ui.help_default;
                this.systemNotice = 'Saved — applied';
                setTimeout(() => { this.systemNotice = ''; }, 3000);
            } catch (e) {
                this.systemError = e.message || 'Save failed';
            }
        },

        backupRealms(srvId) { return this.realms.filter(r => r.server_id === srvId); },

        // 'all' | 'some' | 'none' for the server checkbox (indeterminate when 'some').
        backupServerState(srv) {
            const rs = this.backupRealms(srv.id);
            const n = rs.filter(r => this.backup.realm[r.id]).length;
            if (this.backup.srv[srv.id] && n === rs.length) return 'all';
            return n > 0 ? 'some' : 'none';
        },
        backupToggleServer(srv, on) {
            this.backup.srv[srv.id] = on;
            for (const r of this.backupRealms(srv.id)) this.backup.realm[r.id] = on;
        },
        backupToggleRealm(r, on) {
            this.backup.realm[r.id] = on;
            this.backup.srv[r.server_id] = this.backupRealms(r.server_id).every(x => this.backup.realm[x.id]);
        },
        backupAllSelected() {
            return this.servers.length > 0 && this.servers.every(s => this.backupServerState(s) === 'all');
        },
        backupToggleAll(on) { for (const s of this.servers) this.backupToggleServer(s, on); },

        // Fully selected servers go in `servers=`; realms of partly selected servers in `realms=`.
        backupExportHref() {
            const servers = [], realms = [];
            for (const s of this.servers) {
                const st = this.backupServerState(s);
                if (st === 'all') servers.push(s.id);
                else if (st === 'some') realms.push(...this.backupRealms(s.id).filter(r => this.backup.realm[r.id]).map(r => r.id));
            }
            if (!servers.length && !realms.length && !this.backup.settings) return '';
            const p = new URLSearchParams();
            if (servers.length) p.set('servers', servers.join(','));
            if (realms.length) p.set('realms', realms.join(','));
            if (this.backup.settings) p.set('settings', '1');
            return api.configExportUrl(p.toString());
        },

        // Index export follows the server ticks of the config export above.
        indexExportHref() {
            var ids = this.servers.filter(function(s) { return this.backupServerState(s) !== 'none'; }.bind(this)).map(function(s) { return s.id; });
            if (!ids.length) return '';
            return api.indexExportUrl(ids.length === this.servers.length ? '' : 'servers=' + ids.join(','));
        },

        async indexImportPick(ev) {
            var file = ev.target.files && ev.target.files[0];
            ev.target.value = '';
            if (!file) return;
            this.indexImport = { busy: true, result: null, error: '' };
            try {
                this.indexImport.result = await api.importIndex(file);
                this.loadIndexStats();
            } catch (e) {
                this.indexImport.error = e.message;
            } finally {
                this.indexImport.busy = false;
            }
        },

        async backupPickFile(ev) {
            const file = ev.target.files[0];
            ev.target.value = '';
            Object.assign(this.backup, { file: null, fileName: '', items: null, results: null, decisions: {}, open: {}, error: '' });
            if (!file) return;
            if (file.size > 1 << 20) { this.backup.error = 'File too large (max 1 MB)'; return; }
            try {
                this.backup.file = JSON.parse(await file.text());
            } catch (e) {
                this.backup.error = 'Not a valid JSON file';
                return;
            }
            this.backup.fileName = file.name;
            this.backup.busy = true;
            try {
                this.backup.items = (await this.backupPreviewReq()).items;
            } catch (e) {
                this.backup.error = e.message;
            } finally {
                this.backup.busy = false;
            }
        },
        backupPreviewReq() { return api.configImportPreview(this.backup.file); },

        // Selected value of a row's select; error rows are always 'exclude'.
        backupDecision(it) { return it.status === 'error' ? 'exclude' : (this.backup.decisions[it.key] || ''); },
        backupSetDecision(it, v) {
            if (v) this.backup.decisions[it.key] = v; else delete this.backup.decisions[it.key];
        },

        async backupApply() {
            this.backup.busy = true;
            this.backup.error = '';
            try {
                this.backup.results = {};
                const res = await api.configImportApply(this.backup.file, this.backup.def, this.backup.decisions);
                for (const r of res.items) this.backup.results[r.key] = r;
                await this.loadServersAndRealms();
                await this.loadSettingsData();
                if (this.settingsServerId) await this.loadSettingsRealms(this.settingsServerId);
                if (this.backup.results.settings && this.backup.results.settings.result === 'updated') await this.loadSystemSettings();
            } catch (e) {
                this.backup.results = null;
                this.backup.error = e.message;
            } finally {
                this.backup.busy = false;
            }
        },

        libraryFieldsFor(kind) {
            return (this.libraryKinds && this.libraryKinds[kind]) || [];
        },

        libraryExtensionsText(cat) { return (cat.extensions || []).join(', '); },
        setLibraryExtensions(cat, text) {
            cat.extensions = text.split(',').map(s => s.trim()).filter(Boolean);
        },
        libraryPatternsText(cat) { return (cat.patterns || []).join('\n'); },
        setLibraryPatterns(cat, text) {
            cat.patterns = text.split('\n').map(s => s.trim()).filter(Boolean);
        },

        previewLibraryName() {
            clearTimeout(this._libraryPreviewTimer);
            const name = (this.libraryPreviewName || '').trim();
            if (!name) { this.libraryPreviewResult = null; return; }
            this._libraryPreviewTimer = setTimeout(async () => {
                try {
                    const res = await api.previewLibrary([name]);
                    this.libraryPreviewResult = Array.isArray(res) ? res[0] : null;
                } catch (e) {
                    console.error('previewLibrary error', e);
                }
            }, 300);
        },

        // --- Pattern settings ---

        async loadPatternSettings() {
            try {
                const [patterns, servers] = await Promise.all([api.getParsePatterns(), api.getServers()]);
                this.patternSettingsList = Array.isArray(patterns) ? patterns : [];
                const opts = [];
                for (const srv of (Array.isArray(servers) ? servers : [])) {
                    const realms = await api.getRealms(srv.id).catch(() => []);
                    for (const r of (Array.isArray(realms) ? realms : [])) {
                        const label = (srv.name || srv.host) + ' / ' + r.name;
                        opts.push({ label, server_id: srv.id, channel: r.name });
                    }
                }
                this.patternScopeOptions = opts;
            } catch (e) {
                console.error('loadPatternSettings error', e);
            }
        },

        async setPatternScope(pattern, serverID, channel) {
            const updated = Object.assign({}, pattern, {
                server_id: serverID || null,
                channel: channel || '',
            });
            try {
                await api.updateParsePattern(pattern.id, updated);
                const idx = this.patternSettingsList.findIndex(p => p.id === pattern.id);
                if (idx !== -1) {
                    this.patternSettingsList[idx] = Object.assign({}, this.patternSettingsList[idx], { server_id: serverID || null, channel: channel || '' });
                    this.patternSettingsList = this.patternSettingsList.slice();
                }
            } catch (e) {
                console.error('setPatternScope error', e);
            }
        },

        parseTags(tagsStr) {
            if (!tagsStr) return [];
            try {
                const arr = JSON.parse(tagsStr);
                return Array.isArray(arr) ? arr : [];
            } catch (e) {
                return [];
            }
        },

        openTagEdit(pattern) {
            const tags = this.parseTags(pattern.tags);
            this.patternTagEdit = { id: pattern.id, value: tags.join(', ') };
        },

        async removeTag(pattern, tag) {
            const tags = this.parseTags(pattern.tags).filter(t => t !== tag);
            await this._savePatternTagsArr(pattern, tags);
        },

        async savePatternTags(pattern) {
            if (this.patternTagEdit.id !== pattern.id) return;
            const raw = this.patternTagEdit.value;
            const tags = raw.split(',').map(t => t.trim()).filter(t => t.length > 0);
            this.patternTagEdit = { id: null, value: '' };
            await this._savePatternTagsArr(pattern, tags);
        },

        async _savePatternTagsArr(pattern, tags) {
            try {
                const updated = Object.assign({}, pattern, { tags: JSON.stringify(tags) });
                await api.updateParsePattern(pattern.id, updated);
                // Update local list
                const idx = this.patternSettingsList.findIndex(p => p.id === pattern.id);
                if (idx !== -1) {
                    this.patternSettingsList[idx] = Object.assign({}, this.patternSettingsList[idx], { tags: JSON.stringify(tags) });
                    this.patternSettingsList = this.patternSettingsList.slice();
                }
            } catch (e) {
                console.error('savePatternTags error', e);
            }
        },

        _patternsToYaml(patterns) {
            const lines = ['# xirc pattern export - v1', 'patterns:'];
            for (const p of patterns) {
                lines.push('  - name: ' + JSON.stringify(p.name));
                lines.push('    regex: \'' + (p.regex || '').replace(/'/g, "''") + '\'');
                // field_mapping
                let fm = p.field_mapping;
                if (typeof fm === 'string') {
                    try { fm = JSON.parse(fm); } catch (e) { fm = {}; }
                }
                if (fm && typeof fm === 'object' && Object.keys(fm).length > 0) {
                    lines.push('    field_mapping:');
                    for (const [k, v] of Object.entries(fm)) {
                        lines.push('      ' + k + ': ' + v);
                    }
                } else {
                    lines.push('    field_mapping: {}');
                }
                lines.push('    priority: ' + (p.priority || 0));
                const tags = this.parseTags(p.tags);
                if (tags.length === 0) {
                    lines.push('    tags: []');
                } else {
                    lines.push('    tags:');
                    for (const t of tags) {
                        lines.push('      - ' + JSON.stringify(t));
                    }
                }
            }
            return lines.join('\n') + '\n';
        },

        _downloadText(filename, content, mimeType) {
            const blob = new Blob([content], { type: mimeType });
            const url = URL.createObjectURL(blob);
            const a = document.createElement('a');
            a.href = url;
            a.download = filename;
            document.body.appendChild(a);
            a.click();
            document.body.removeChild(a);
            URL.revokeObjectURL(url);
        },

        _exportDateStr() {
            const d = new Date();
            const pad = n => String(n).padStart(2, '0');
            return d.getFullYear() + '-' + pad(d.getMonth() + 1) + '-' + pad(d.getDate());
        },

        exportPatternsYAML() {
            if (!this.patternSettingsList.length) {
                alert('No patterns to export. Open the Patterns tab first.');
                return;
            }
            const yaml = this._patternsToYaml(this.patternSettingsList);
            this._downloadText('mxirc-patterns-' + this._exportDateStr() + '.yaml', yaml, 'text/yaml');
        },

        exportPatternsJSON() {
            if (!this.patternSettingsList.length) {
                alert('No patterns to export. Open the Patterns tab first.');
                return;
            }
            this.exportPatternsDialog.json = this._buildPatternsExportJSON();
            this.exportPatternsDialog.copied = false;
            this.exportPatternsDialog.open = true;
        },

        _buildPatternsExportJSON() {
            const data = this.patternSettingsList.map(p => {
                let fm = p.field_mapping;
                if (typeof fm === 'string') { try { fm = JSON.parse(fm); } catch (e) { fm = {}; } }
                return {
                    name: p.name,
                    regex: p.regex,
                    field_mapping: fm || {},
                    priority: p.priority || 0,
                    tags: this.parseTags(p.tags),
                };
            });
            return JSON.stringify({ patterns: data }, null, 2);
        },

        closeExportPatternsDialog() {
            this.exportPatternsDialog.open = false;
        },

        downloadExportedPatternsJSON() {
            this._downloadText('mxirc-patterns-' + this._exportDateStr() + '.json', this.exportPatternsDialog.json, 'application/json');
        },

        async copyExportedPatternsJSON() {
            try {
                await navigator.clipboard.writeText(this.exportPatternsDialog.json);
                this.exportPatternsDialog.copied = true;
                setTimeout(() => { this.exportPatternsDialog.copied = false; }, 2000);
            } catch (e) {
                console.error('copyExportedPatternsJSON failed', e);
            }
        },

        async importPatternsFile(event) {
            this.patternImportMsg = '';
            this.patternImportError = false;
            const file = event.target.files && event.target.files[0];
            if (!file) return;
            // Reset input so same file can be re-selected
            event.target.value = '';
            const text = await file.text();
            let patterns = [];
            const lower = file.name.toLowerCase();
            try {
                if (lower.endsWith('.json')) {
                    const parsed = JSON.parse(text);
                    patterns = Array.isArray(parsed) ? parsed : (Array.isArray(parsed.patterns) ? parsed.patterns : []);
                } else {
                    // Minimal YAML parser for the specific export format
                    patterns = this._parseExportYaml(text);
                }
            } catch (e) {
                this.patternImportMsg = 'Parse error: ' + e.message;
                this.patternImportError = true;
                return;
            }
            if (!patterns.length) {
                this.patternImportMsg = 'No patterns found in file.';
                this.patternImportError = true;
                return;
            }
            try {
                const res = await api.importParsePatterns(patterns);
                this.patternImportMsg = 'Imported ' + (res.imported || 0) + ', skipped ' + (res.skipped || 0) + '.';
                this.patternImportError = false;
                await this.loadPatternSettings();
            } catch (e) {
                this.patternImportMsg = 'Import failed: ' + e.message;
                this.patternImportError = true;
            }
            // Auto-clear message after 5 seconds
            setTimeout(() => { this.patternImportMsg = ''; }, 5000);
        },

        // Minimal line-based YAML parser — handles only the mxirc export format.
        _parseExportYaml(text) {
            const lines = text.split('\n');
            const patterns = [];
            let cur = null;
            let inFieldMapping = false;
            let inTags = false;

            for (let i = 0; i < lines.length; i++) {
                const raw = lines[i];
                const stripped = raw.trimEnd();

                // Skip comment and top-level "patterns:" key
                if (stripped.startsWith('#') || stripped.trim() === 'patterns:') continue;

                // New pattern entry: "  - name: ..."
                const newEntry = stripped.match(/^\s+-\s+name:\s*(.*)/);
                if (newEntry) {
                    if (cur) patterns.push(cur);
                    cur = { name: _yamlUnquote(newEntry[1].trim()), regex: '', field_mapping: {}, priority: 0, tags: [] };
                    inFieldMapping = false;
                    inTags = false;
                    continue;
                }

                if (!cur) continue;

                // Detect block keys at pattern level (indent ~4)
                const keyVal = stripped.match(/^(\s+)(\w+):\s*(.*)/);
                if (!keyVal) continue;
                const keyIndent = keyVal[1].length;
                const key = keyVal[2];
                const val = keyVal[3].trim();

                if (keyIndent <= 4 && key === 'field_mapping') {
                    inFieldMapping = true;
                    inTags = false;
                    if (val && val !== '{}') {
                        // inline: unlikely in our format but handle anyway
                    }
                    continue;
                }
                if (keyIndent <= 4 && key === 'tags') {
                    inFieldMapping = false;
                    inTags = true;
                    if (val === '[]') { cur.tags = []; inTags = false; }
                    continue;
                }
                if (keyIndent <= 4 && key === 'regex') {
                    inFieldMapping = false;
                    inTags = false;
                    cur.regex = _yamlUnquote(val);
                    continue;
                }
                if (keyIndent <= 4 && key === 'priority') {
                    inFieldMapping = false;
                    inTags = false;
                    cur.priority = parseInt(val, 10) || 0;
                    continue;
                }

                // field_mapping sub-key (indent 6+)
                if (inFieldMapping && keyIndent >= 6) {
                    cur.field_mapping[key] = parseInt(val, 10) || val;
                    continue;
                }

                // tag list item: "      - value"
                if (inTags) {
                    const tagItem = stripped.match(/^\s+-\s+(.*)/);
                    if (tagItem) {
                        cur.tags.push(_yamlUnquote(tagItem[1].trim()));
                    }
                    continue;
                }

                // If we hit any other key at pattern indent, reset sub-mode
                if (keyIndent <= 4) {
                    inFieldMapping = false;
                    inTags = false;
                }
            }
            if (cur) patterns.push(cur);
            return patterns;

            function _yamlUnquote(s) {
                if (!s) return '';
                if ((s.startsWith('"') && s.endsWith('"')) || (s.startsWith("'") && s.endsWith("'"))) {
                    const inner = s.slice(1, -1);
                    // Unescape single-quote doubling ('') for single-quoted strings
                    if (s.startsWith("'")) return inner.replace(/''/g, "'");
                    return inner.replace(/\\"/g, '"').replace(/\\\\/g, '\\');
                }
                return s;
            }
        },

        testPattern() {
            this.patternTesterResult = null;
            const line = this.patternTesterLine.trim();
            if (!line) return;
            const sorted = this.patternSettingsList.slice().sort((a, b) => (b.priority || 0) - (a.priority || 0));
            for (const p of sorted) {
                if (!p.enabled) continue;
                let re;
                try { re = new RegExp(p.regex); } catch (e) { continue; }
                const m = re.exec(line);
                if (!m) continue;
                // Named groups first; legacy positional field_mapping as fallback
                let fm = p.field_mapping;
                if (typeof fm === 'string') { try { fm = JSON.parse(fm); } catch (e) { fm = {}; } }
                const knownFields = ['pack_number', 'filename', 'filesize', 'downloads_count', 'bot_nick'];
                const fields = [];
                for (const field of knownFields) {
                    if (m.groups && m.groups[field] !== undefined) {
                        fields.push({ name: field, value: m.groups[field] || '' });
                    } else if (fm && fm[field] != null) {
                        const idx = parseInt(fm[field], 10);
                        if (!isNaN(idx)) {
                            fields.push({ name: field, value: m[idx] != null ? m[idx] : '' });
                        }
                    }
                }
                this.patternTesterResult = { matched: true, name: p.name, priority: p.priority, fields };
                return;
            }
            this.patternTesterResult = { matched: false };
        },

        // --- Setup wizard ---

        async checkSetup() {
            try {
                const status = await api.getSetupStatus();
                if (!status.required) return;
                this.setupRequired = true;
                try {
                    const defaults = await api.getSetupDefaults();
                    this.setupMappings = (status.bad_dirs || []).map(dir => ({
                        old_dir: dir,
                        new_dir: dir.toLowerCase().includes('download') ? defaults.downloads_dir : defaults.videos_dir,
                        suggestion: dir.toLowerCase().includes('download') ? defaults.downloads_dir : defaults.videos_dir,
                    }));
                } catch (e) {
                    console.error('setup defaults error', e);
                    this.setupRequired = false;
                }
            } catch (e) {
                console.error('setup check error', e);
            }
        },

        async applySetup() {
            const mappings = this.setupMappings.map(m => ({ old_dir: m.old_dir, new_dir: m.new_dir }));
            try {
                await api.completeSetup(mappings);
                this.setupRequired = false;
                this.setupBanner = true;
            } catch (e) {
                console.error('setup complete error', e);
            }
        },

        cancelSetup() {
            // Apply defaults without prompting
            this.setupMappings = this.setupMappings.map(m => ({ ...m, new_dir: m.suggestion }));
            this.applySetup();
        },

        // --- Auth ---

        async loadGuide() {
            try {
                const res = await fetch((window.XIRC_PREFIX || '') + '/guide.md');
                if (res.ok) this.guide = parseGuide(await res.text());
            } catch (e) { console.error('loadGuide', e); }
        },

        _helpMode() { return (this.me && this.me.help_default) || 'first_time'; },

        helpIsOpen(id) {
            if (id in this.helpOpen) return this.helpOpen[id];
            const mode = this._helpMode();
            if (mode === 'never') return false;
            if (mode === 'always') return true;
            return lsGet('help-closed:' + id) !== '1';
        },

        helpToggled(id, open) {
            if (this.helpIsOpen(id) === open) return; // programmatic sync, not a user action
            this.helpOpen = Object.assign({}, this.helpOpen, { [id]: open });
            if (!open && this._helpMode() === 'first_time') lsSet('help-closed:' + id, '1');
        },

        helpShow(id) { this.helpOpen = Object.assign({}, this.helpOpen, { [id]: true }); },

        // In-guide links (#anchor) open the Help page at that section.
        helpLinkClick(ev) {
            const a = ev.target.closest('a[href^="#"]');
            if (!a) return;
            ev.preventDefault();
            this.setView('help');
            const id = a.getAttribute('href').slice(1);
            this.$nextTick(() => {
                const el = document.getElementById('help-' + id);
                if (el) el.scrollIntoView({ behavior: 'smooth' });
            });
        },

        async loadMe() {
            // Unreachable server (still at the CLI wizard, restarting): cover
            // the app with the login screen and retry, instead of rendering it
            // with no principal.
            const offline = 'Server not reachable — retrying…';
            let res;
            try {
                res = await fetch(_apiBase + '/auth/me');
            } catch (e) {
                this.me = null;
                this.authMode = this.authMode || 'login';
                this.authForm.error = offline;
                await new Promise(r => setTimeout(r, 2000));
                return this.loadMe();
            }
            if (this.authForm.error === offline) this.authForm.error = '';
            const data = await res.json().catch(() => ({}));
            if (res.ok && data.username) { this.me = data; this.authMode = ''; return true; }
            this.me = null;
            this.authMode = data.setup_required ? 'setup' : 'login';
            return false;
        },

        async submitAuth() {
            const f = this.authForm;
            f.error = '';
            if (this.authMode === 'setup' && f.password !== f.password2) { f.error = 'Passwords do not match'; return; }
            try {
                this.me = this.authMode === 'setup'
                    ? await api.setupAdmin(f.username, f.password)
                    : await api.login(f.username, f.password);
                this.authForm = { username: '', password: '', password2: '', error: '' };
                this.authMode = '';
                await this.init();
            } catch (e) { f.error = e.message; }
        },

        async logout() {
            await api.logout().catch(() => {});
            location.reload();
        },

        async loadUsers() { this.users = await api.getUsers().catch(() => []) || []; },

        async addUser() {
            try {
                await api.createUser(this.newUser);
                this.newUser = { username: '', password: '', role: 'user' };
                await this.loadUsers();
            } catch (e) { alert(e.message); }
        },

        async setUserRole(u, role) {
            if (!confirm("Change " + u.username + "'s role to '" + role + "'?")) { await this.loadUsers(); return; }
            try { await api.updateUser(u.id, { role }); } catch (e) { alert(e.message); }
            await this.loadUsers();
        },

        async resetUserPassword(u) {
            const pw = prompt('New password for ' + u.username + ' (min 8 chars)');
            if (!pw) return;
            try { await api.updateUser(u.id, { password: pw }); alert('Password changed; ' + u.username + ' was logged out.'); }
            catch (e) { alert(e.message); }
        },

        async deleteUser(u) {
            if (!confirm('Delete user ' + u.username + '?')) return;
            try { await api.deleteUser(u.id); } catch (e) { alert(e.message); }
            await this.loadUsers();
        },

        // --- Init ---

        async init() {
            if (!this._authListener) {
                this._authListener = true;
                window.addEventListener('beforeunload', (e) => {
                    if (this.fmTextDirty()) { e.preventDefault(); e.returnValue = ''; }
                });
                window.addEventListener('xirc:unauthorized', () => { this.me = null; this.authMode = 'login'; });
            }
            if (!(await this.loadMe())) return; // overlay shown; submitAuth() re-runs init()
            this.loadGuide();
            if (this.debugBots) this.loadDownloads();
            await this.loadCaps();
            if (this.isAdmin) await this.checkSetup();

            // Load disk stats and refresh every 30 seconds
            await this.loadDiskStats();
            this.loadIndexStats();
            var self = this;
            clearInterval(this._diskStatsTimer);
            this._diskStatsTimer = setInterval(function() { self.loadDiskStats(); }, 30000);

            // Restore layout prefs from localStorage
            this._channelLayout = {};
            for (let i = 0; i < localStorage.length; i++) {
                const k = localStorage.key(i);
                if (k && k.startsWith('mxirc_layout_')) {
                    this._channelLayout[k.slice('mxirc_layout_'.length)] = localStorage.getItem(k);
                }
            }
            this.statsOnlyDefault = localStorage.getItem('mxirc_stats_only') === 'true';

            await this.loadServersAndRealms();

            // Load downloads
            await this.loadDownloads();

            // Load saved searches
            await this.loadSavedSearches();

            // Load errors
            if (this.isAdmin) await this.loadErrors();
            this.loadDiscoveryUnseen();

            // Start WebSocket
            this.wsConnect();
        },
    }));
});
