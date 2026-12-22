package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/RealDtx/maxwell-irc/db"
	ircpkg "github.com/RealDtx/maxwell-irc/irc"
)

func (s *Server) handleServers(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.handleGetServers(w, r)
	case http.MethodPost:
		s.handleCreateServer(w, r)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleServerByID(w http.ResponseWriter, r *http.Request) {
	suffix := strings.TrimPrefix(r.URL.Path, "/api/servers/")
	if strings.HasSuffix(suffix, "/realms") {
		// GET /api/servers/{id}/realms
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		idStr := strings.TrimSuffix(suffix, "/realms")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil || id == 0 {
			writeError(w, http.StatusBadRequest, "invalid id")
			return
		}
		realms, err := s.store.GetRealms(id)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if realms == nil {
			realms = []db.Realm{}
		}
		writeJSON(w, http.StatusOK, realms)
		return
	}
	if idStr, ok := strings.CutSuffix(suffix, "/auth-password"); ok {
		s.handleServerAuthPassword(w, r, idStr)
		return
	}
	if idStr, ok := strings.CutSuffix(suffix, "/register-nick"); ok {
		s.handleRegisterNick(w, r, idStr)
		return
	}
	// /api/servers/{id} — PUT or DELETE
	switch r.Method {
	case http.MethodPut:
		s.handleUpdateServer(w, r)
	case http.MethodDelete:
		s.handleDeleteServer(w, r)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleRealms(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.handleGetRealms(w, r)
	case http.MethodPost:
		s.handleCreateRealm(w, r)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleGetRealms(w http.ResponseWriter, r *http.Request) {
	serverIDStr := r.URL.Query().Get("server_id")
	serverID, err := strconv.ParseInt(serverIDStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "server_id is required")
		return
	}
	realms, err := s.store.GetRealms(serverID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if realms == nil {
		realms = []db.Realm{}
	}
	writeJSON(w, http.StatusOK, realms)
}

func (s *Server) handleRealmByID(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPut:
		s.handleUpdateRealm(w, r)
	case http.MethodDelete:
		s.handleDeleteRealm(w, r)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleGetServers(w http.ResponseWriter, r *http.Request) {
	servers, err := s.store.GetServers()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if servers == nil {
		servers = []db.Server{}
	}
	writeJSON(w, http.StatusOK, servers)
}

// serverRequest adds the write-only password to db.Server, whose
// AuthPassword is json:"-" so it never appears in responses.
type serverRequest struct {
	db.Server
	Password string `json:"auth_password"`
}

// authPassword is the password to store: an empty request value keeps the
// current one, and no auth method means no password.
func (req serverRequest) authPassword(current string) string {
	if req.AuthMethod == "" || req.AuthMethod == "none" {
		return ""
	}
	if req.Password != "" {
		return req.Password
	}
	return current
}

// validDiscoveryMode defaults an empty discovery_mode to normal and
// reports whether it is normal or aggressive.
func (req *serverRequest) validDiscoveryMode() bool {
	if req.DiscoveryMode == "" {
		req.DiscoveryMode = "normal"
	}
	return req.DiscoveryMode == "normal" || req.DiscoveryMode == "aggressive"
}

func (s *Server) handleCreateServer(w http.ResponseWriter, r *http.Request) {
	req := serverRequest{Server: db.Server{TLSVerify: true}} // new servers verify unless the request says otherwise
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !req.validDiscoveryMode() {
		writeError(w, http.StatusBadRequest, "discovery_mode must be normal or aggressive")
		return
	}
	srv := req.Server
	srv.AuthPassword = req.authPassword("")
	if strings.TrimSpace(srv.Nickname) == "" {
		writeError(w, http.StatusBadRequest, "nickname is required")
		return
	}
	if err := s.store.CreateServer(&srv); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.ircMgr != nil {
		s.ircMgr.ReloadServer(srv.ID)
	}
	writeJSON(w, http.StatusCreated, srv)
}

func (s *Server) handleUpdateServer(w http.ResponseWriter, r *http.Request) {
	idStr := path.Base(r.URL.Path)
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id == 0 {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	existing, err := s.store.GetServer(id)
	if err != nil || existing == nil {
		writeError(w, http.StatusNotFound, "server not found")
		return
	}
	var req serverRequest
	req.TLSVerify = existing.TLSVerify // decoding keeps it when the request omits it
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !req.validDiscoveryMode() {
		writeError(w, http.StatusBadRequest, "discovery_mode must be normal or aggressive")
		return
	}
	srv := req.Server
	if strings.TrimSpace(srv.Nickname) == "" {
		writeError(w, http.StatusBadRequest, "nickname is required")
		return
	}
	srv.ID = id
	srv.AuthPassword = req.authPassword(existing.AuthPassword)
	if err := s.store.UpdateServer(&srv); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.ircMgr != nil {
		s.ircMgr.ReloadServer(srv.ID)
	}
	writeJSON(w, http.StatusOK, srv)
}

func (s *Server) handleDeleteServer(w http.ResponseWriter, r *http.Request) {
	idStr := path.Base(r.URL.Path)
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id == 0 {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	// Deleting a server deletes its downloads: one waiting for a decision would
	// leave its file stranded in temp_dir.
	waiting, err := s.store.GetDownloads("conflict")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, d := range waiting {
		if d.ServerID == id {
			writeError(w, http.StatusConflict, "downloads of this server are waiting because a file exists; decide or cancel them first")
			return
		}
	}
	// The server's downloads go with it. Cancelling the live ones ends their
	// transfers; the partial files of all of them are removed afterwards.
	rows, err := s.store.GetDownloads("")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var gone []db.Download
	for _, d := range rows {
		if d.ServerID != id {
			continue
		}
		gone = append(gone, d)
		if s.engine != nil && (d.Status == "queued" || d.Status == "downloading") {
			s.engine.Cancel(d.ID) // refused only if it has just finished
		}
	}
	if err := s.store.DeleteServer(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.removeParts(gone)
	if s.ircMgr != nil {
		s.ircMgr.RemoveServer(id)
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleCreateRealm(w http.ResponseWriter, r *http.Request) {
	realm := db.Realm{IndexExpiryDays: db.DefaultIndexExpiryDays} // fields the client omits keep their defaults
	if err := json.NewDecoder(r.Body).Decode(&realm); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if realm.ServerID == 0 {
		writeError(w, http.StatusBadRequest, "server_id is required")
		return
	}
	if m := realm.DCCSSL; m != "" && m != "require" && m != "off" {
		writeError(w, http.StatusBadRequest, `dcc_ssl must be "", "require" or "off"`)
		return
	}
	if realm.IndexExpiryDays < 0 || realm.IndexExpiryDays > 3650 {
		writeError(w, http.StatusBadRequest, "index_expiry_days must be 0–3650")
		return
	}
	realm.Enabled = true
	if err := s.store.CreateRealm(&realm); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.ircMgr != nil {
		s.ircMgr.ReloadRealms(realm.ServerID)
	}
	writeJSON(w, http.StatusCreated, realm)
}

func (s *Server) handleUpdateRealm(w http.ResponseWriter, r *http.Request) {
	idStr := strings.TrimPrefix(r.URL.Path, "/api/realms/")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id == 0 {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	// Decode onto the stored realm so fields the client omits keep their values.
	existing, err := s.store.GetRealm(id)
	if err != nil || existing == nil {
		writeError(w, http.StatusNotFound, "realm not found")
		return
	}
	realm := *existing
	if err := json.NewDecoder(r.Body).Decode(&realm); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if realm.ServerID == 0 {
		writeError(w, http.StatusBadRequest, "server_id is required")
		return
	}
	if m := realm.DCCSSL; m != "" && m != "require" && m != "off" {
		writeError(w, http.StatusBadRequest, `dcc_ssl must be "", "require" or "off"`)
		return
	}
	if realm.IndexExpiryDays < 0 || realm.IndexExpiryDays > 3650 {
		writeError(w, http.StatusBadRequest, "index_expiry_days must be 0–3650")
		return
	}
	realm.ID = id
	realm.Enabled = true
	if err := s.store.UpdateRealm(&realm); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.ircMgr != nil {
		s.ircMgr.ReloadRealms(realm.ServerID)
	}
	writeJSON(w, http.StatusOK, realm)
}

func (s *Server) handleDeleteRealm(w http.ResponseWriter, r *http.Request) {
	idStr := strings.TrimPrefix(r.URL.Path, "/api/realms/")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id == 0 {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	realm, err := s.store.GetRealm(id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "realm not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.store.DeleteRealm(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.ircMgr != nil {
		s.ircMgr.ReloadRealms(realm.ServerID)
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// handleServerAuthPassword: GET /api/servers/{id}/auth-password (admin-only via
// adminOnly). The NickServ/SASL password is stored reversibly on purpose — the
// client needs it in clear to identify — so admins can read it back.
func (s *Server) handleServerAuthPassword(w http.ResponseWriter, r *http.Request, idStr string) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id == 0 {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	srv, err := s.store.GetServer(id)
	if err != nil || srv == nil {
		writeError(w, http.StatusNotFound, "server not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"auth_password": srv.AuthPassword})
}

// handleRegisterNick: POST /api/servers/{id}/register-nick {password, email}.
// Sends NickServ REGISTER on the live connection and stores the password
// (auth method none → nickserv) without reconnecting.
func (s *Server) handleRegisterNick(w http.ResponseWriter, r *http.Request, idStr string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id == 0 {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	var req struct {
		Password string `json:"password"`
		Email    string `json:"email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Password == "" || req.Email == "" {
		writeError(w, http.StatusBadRequest, "password and email are required")
		return
	}
	if strings.ContainsAny(req.Password+req.Email, " \t") || ircpkg.HasLineBreak(req.Password, req.Email) {
		writeError(w, http.StatusBadRequest, "password and email must not contain spaces")
		return
	}
	srv, err := s.store.GetServer(id)
	if err != nil || srv == nil {
		writeError(w, http.StatusNotFound, "server not found")
		return
	}
	var conn *ircpkg.Connection
	if s.ircMgr != nil {
		conn = s.ircMgr.GetConnection(id)
	}
	if conn == nil {
		writeError(w, http.StatusConflict, "server is not connected")
		return
	}
	if err := conn.RegisterNick(req.Password, req.Email); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	srv.AuthPassword = req.Password
	if srv.AuthMethod == "" || srv.AuthMethod == "none" {
		srv.AuthMethod = "nickserv"
	}
	if err := s.store.UpdateServer(srv); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "sent", "auth_method": srv.AuthMethod})
}
