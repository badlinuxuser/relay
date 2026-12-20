// Package server поднимает HTTP API бэкенда: сессии, потоковые запросы (SSE),
// подтверждения, сравнение моделей, процессы и OpenAI-совместимый шлюз.
package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"relay/internal/agent"
	"relay/internal/builder"
	"relay/internal/catalog"
	"relay/internal/config"
	"relay/internal/keystore"
	"relay/internal/mcp"
	"relay/internal/oauth"
	"relay/internal/proto"
	"relay/internal/provider"
	"relay/internal/router"
	"relay/internal/runner"
	"relay/internal/seed"
	"relay/internal/session"
	"relay/internal/settings"
	"relay/internal/skills"
	"relay/internal/tools"
	"relay/internal/ultra"
	"relay/internal/usage"
)

type Server struct {
	cfg    *config.Config
	token  string
	home   string
	keys   *keystore.Store
	router *router.Router
	cat    *catalog.Catalog
	usage  *usage.Tracker
	store  *session.Store
	set    *settings.Store
	procs  *runner.Manager
	agent  *agent.Agent

	mcp     *mcp.Manager     // the MCP servers of mcp.json
	skills  *skills.Manager  // the skills in skills/
	broker  *oauth.Broker    // signs the user in to connectors
	builder *builder.Builder // the tools with which the agent extends Relay

	addr string // the address that the daemon listens on (for the OAuth callback)

	mu        sync.Mutex
	approvals map[string]chan string
	ultras    map[string]*ultraRun // Ultra-Coding: the dialogue and the team of each session

	loopback bool // слушаем только loopback: включена защита от DNS rebinding

	Done chan struct{}
	once sync.Once
}

func New(cfg *config.Config, home, token string) *Server {
	tr := usage.Load(filepath.Join(home, "usage.json"))
	ks := keystore.Open(filepath.Join(home, "keys.json"))
	rt := router.New(cfg, tr, ks)
	cat := catalog.New(cfg, rt.Keys)
	cat.UseCache(filepath.Join(home, "catalog-cache.json"))
	rt.SetCatalog(cat)
	if err := config.EnsureLayout(home); err != nil {
		log.Printf("cannot create the extension folders in %s: %v", home, err)
	}
	// base skills, prompts and example tools as files that the user can edit (see internal/seed)
	if res, err := seed.Run(home, skills.BuiltinFS()); err != nil {
		log.Printf("could not write some default files to %s: %v", home, err)
	} else if n := len(res.Created) + len(res.Updated) + len(res.Removed); n > 0 {
		log.Printf("default skills, prompts and mascots: %d files made, updated or removed in %s", n, home)
	}
	mcp.ClientVersion = proto.Version
	legacy := map[string]mcp.ServerConfig{} // the old [[mcp]] section of config.toml keeps working
	for _, m := range cfg.MCP {
		if id, c, ok := mcp.LegacyServer(m.Name, m.Command, m.Args, m.Env); ok {
			legacy[id] = c
		} else {
			log.Printf("mcp %q in config.toml is ignored: it needs a command and a name of letters, digits, - or _", m.Name)
		}
	}
	s := &Server{
		cfg:       cfg,
		mcp:       mcp.NewManager(config.MCPPath(home), config.MCPTrustPath(home), legacy),
		skills:    skills.NewManager(config.SkillsDir(home), config.SkillsState(home)),
		token:     token,
		home:      home,
		keys:      ks,
		loopback:  isLoopback(cfg.Listen),
		router:    rt,
		cat:       cat,
		usage:     tr,
		store:     session.NewStore(filepath.Join(home, "sessions")),
		set:       settings.Open(home),
		procs:     runner.NewManager(cfg.Processes),
		approvals: map[string]chan string{},
		ultras:    map[string]*ultraRun{},
		Done:      make(chan struct{}),
	}
	s.addr = cfg.Listen
	s.broker = oauth.NewBroker(oauth.NewStore(config.AuthDir(home)))
	s.mcp.SetOAuth(s.broker, s.redirectURI)
	s.builder = &builder.Builder{Home: home, MCP: s.mcp, Skills: s.skills, Callback: s.redirectURI}
	s.agent = &agent.Agent{Cfg: cfg, Router: rt, Extra: s.extraTools, Skills: s.skills, Auth: s.mcp,
		Suggest: func() bool { return s.set.Get().SuggestTools },
		Context: func() agent.ContextPolicy {
			c := s.set.Get().ContextSwitch
			return agent.ContextPolicy{Enabled: c.Enabled, Auto: c.Auto, Tokens: c.Tokens}
		},
		TmpDir: func(sess *session.Session) string {
			d, err := s.store.EnsureTmp(sess.ID)
			if err != nil {
				log.Printf("cannot make the scratch folder of session %s: %v", sess.ID, err)
				return ""
			}
			return d
		},
		Save:         func(sess *session.Session) { _ = s.store.Save(sess) },
		TeamTools:    s.teamTools,
		TeamPrompt:   s.teamPrompt,
		BeforeFinish: s.teamNudge,
		FileTools: func(ws string) []tools.Tool {
			list, _ := tools.LoadFileTools(config.ToolsDir(home), ws)
			return list
		}}
	cat.Warm() // start looking for models right away: Ollama, Gemini, ...
	return s
}

// Procs даёт доступ к менеджеру процессов (автозапуск и остановка из main).
func (s *Server) Procs() *runner.Manager { return s.procs }

// StartExtensions starts the MCP servers of mcp.json and the old config.toml, and begins to
// watch mcp.json and skills/. A server that cannot start is reported in its state, not here.
func (s *Server) StartExtensions() {
	s.mcp.Start()
	s.skills.Start()
}

// extraTools are the tools that the agent has besides the basic ones: the builders (which are
// there from the start) and the tools of the connected MCP servers.
func (s *Server) extraTools() []tools.Tool {
	out := s.builder.Tools()
	if s.set.Get().SuggestTools {
		out = append(out, s.builder.Propose()) // the offer to build what is missing
	}
	return append(out, tools.MCPTools(s.mcp.Tools(), s.mcp)...)
}

// SetAddr tells the server where it listens, once the listener exists. The OAuth callback
// address is made from it, so a fixed listen port keeps the registered callback valid.
func (s *Server) SetAddr(addr string) { s.addr = addr }

// redirectURI is the address that a service sends the browser back to after the sign-in.
func (s *Server) redirectURI() string {
	host, port, err := net.SplitHostPort(s.addr)
	if err != nil {
		return ""
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/oauth/callback"
}

// Close stops the MCP servers and the managed processes.
func (s *Server) Close() {
	s.mcp.Close()
	s.skills.Close()
	s.procs.StopAll()
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true, "version": proto.Version})
	})
	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.HandleFunc("GET /api/models", s.handleModels)
	mux.HandleFunc("GET /api/sessions", s.handleSessions)
	mux.HandleFunc("GET /api/session-list", s.handleSessionList)
	mux.HandleFunc("POST /api/sessions/prune", s.handlePruneSessions)
	mux.HandleFunc("DELETE /api/sessions/{id}", s.handleDeleteSession)
	mux.HandleFunc("GET /api/settings", s.handleGetSettings)
	mux.HandleFunc("POST /api/settings", s.handleSetSettings)
	mux.HandleFunc("GET /api/mascots", s.handleMascotList)
	mux.HandleFunc("GET /api/mascots/{id}/preview", s.handleMascotPreview)
	mux.HandleFunc("POST /api/sessions", s.handleCreateSession)
	mux.HandleFunc("GET /api/sessions/{id}", s.handleGetSession)
	mux.HandleFunc("POST /api/sessions/{id}/settings", s.handleSettings)
	mux.HandleFunc("POST /api/sessions/{id}/messages", s.handleSend)
	mux.HandleFunc("GET /api/sessions/{id}/ultra", s.handleUltraInfo)
	mux.HandleFunc("POST /api/approvals/{id}", s.handleApproval)
	mux.HandleFunc("POST /api/compare", s.handleCompare)
	mux.HandleFunc("POST /api/processes/{name}/{action}", s.handleProcess)
	mux.HandleFunc("POST /api/shutdown", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true})
		s.once.Do(func() { close(s.Done) })
	})
	mux.HandleFunc("GET /oauth/callback", s.broker.HandleCallback)
	mux.HandleFunc("GET /api/tools", s.handleTools)
	mux.HandleFunc("GET /api/mcp/{id}/authorization", s.handleMCPAuthorizationDescription)
	mux.HandleFunc("POST /api/mcp/{id}/authorize", s.handleMCPAuthorize)
	mux.HandleFunc("POST /api/connections/{id}/client", s.handleConnectionClient)
	mux.HandleFunc("GET /api/mcp", s.handleMCPList)
	mux.HandleFunc("GET /api/connections", s.handleConnections)
	mux.HandleFunc("GET /api/oauth/providers", s.handleOAuthProviders)
	mux.HandleFunc("DELETE /api/connections/{id}", s.handleConnectionDisconnect)
	mux.HandleFunc("POST /api/connections/{id}/revoke", s.handleConnectionRevoke)
	mux.HandleFunc("DELETE /api/connections/{id}/forget", s.handleConnectionForget)
	mux.HandleFunc("POST /api/mcp/{id}/{action}", s.handleMCPAction)
	mux.HandleFunc("GET /api/skills", s.handleSkillsList)
	mux.HandleFunc("POST /api/skills/{name}/{action}", s.handleSkillAction)
	mux.HandleFunc("GET /api/keys", s.handleKeys)
	mux.HandleFunc("POST /api/keys", s.handleAddKey)
	mux.HandleFunc("DELETE /api/keys/{provider}/{id}", s.handleDeleteKey)
	mux.HandleFunc("GET /ui/keys", s.handleKeysPage)
	mux.HandleFunc("GET /ui/connections", s.handleConnectionsPage)
	mux.HandleFunc("GET /ui/help", s.handleHelpPage)
	mux.HandleFunc("GET /ui/settings", s.handleSettingsPage)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/ui/keys", http.StatusFound)
	})
	mux.HandleFunc("GET /v1/models", s.handleGatewayModels)
	mux.HandleFunc("GET /v1/models/{id...}", s.handleGatewayModel)
	mux.HandleFunc("POST /v1/chat/completions", s.handleGatewayChat)
	mux.HandleFunc("POST /v1/responses", s.handleGatewayResponses)
	mux.HandleFunc("POST /v1/messages", s.handleAnthropicMessages)
	mux.HandleFunc("POST /v1/messages/count_tokens", s.handleAnthropicCount)
	return s.auth(mux)
}

func isLoopback(listen string) bool {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return false
	}
	switch host {
	case "127.0.0.1", "localhost", "::1", "[::1]":
		return true
	}
	return false
}

func hostAllowed(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}
	switch strings.Trim(host, "[]") {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// защита от DNS rebinding: страница и API отвечают только на loopback-имена
		if s.loopback && !hostAllowed(r.Host) {
			httpErr(w, 403, "forbidden host")
			return
		}
		p := r.URL.Path
		if p == "/api/health" || p == "/" || p == "/oauth/callback" || strings.HasPrefix(p, "/ui/") {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(p, "/v1/") && gwCORS(w, r) {
			return
		}
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if tok == "" { // Anthropic-style and Azure-style clients send the key in their own headers
			tok = r.Header.Get("x-api-key")
		}
		if tok == "" {
			tok = r.Header.Get("api-key")
		}
		if subtle.ConstantTimeCompare([]byte(tok), []byte(s.token)) != 1 {
			httpErr(w, 401, "unauthorized: pass the token from daemon.json as a Bearer token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ---- вспомогательные ---------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func httpErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"message": msg}})
}

func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 16<<20)).Decode(v)
}

type sse struct {
	w  http.ResponseWriter
	f  http.Flusher
	mu sync.Mutex
}

func newSSE(w http.ResponseWriter) (*sse, bool) {
	f, ok := w.(http.Flusher)
	if !ok {
		return nil, false
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(200)
	f.Flush()
	return &sse{w: w, f: f}, true
}

func (s *sse) send(ev proto.Event) {
	b, err := json.Marshal(ev)
	if err != nil {
		return
	}
	s.mu.Lock()
	fmt.Fprintf(s.w, "data: %s\n\n", b)
	s.f.Flush()
	s.mu.Unlock()
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func sessionInfo(sess *session.Session, withMessages bool) proto.SessionInfo {
	si := proto.SessionInfo{
		ID: sess.ID, Title: sess.Title, Mode: sess.Mode, Model: sess.Model,
		Preset: sess.Preset, Agent: sess.Agent, Workspace: sess.Workspace, Updated: sess.Updated,
		TokensIn: sess.TokensIn, TokensOut: sess.TokensOut, Cost: sess.Cost, Context: sess.LastIn,
		Team: sess.Team, Segment: sess.Segment,
	}
	if withMessages {
		si.Messages = sess.Messages
	}
	return si
}

// ---- обработчики -------------------------------------------------------------

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	st := proto.StatusResp{
		Version:     proto.Version,
		Workspace:   s.workspace(""),
		DefaultMode: s.defaultMode(),
		Settings:    s.set.Get(),
		Processes:   s.procs.Status(),
		Usage:       map[string]proto.UsageEntry{},
	}
	for _, name := range config.ValidModes {
		if md, ok := s.cfg.Modes[name]; ok {
			st.Modes = append(st.Modes, proto.ModeInfo{Name: name, Effort: config.EffortFor(name), MaxSteps: md.MaxSteps})
		}
	}
	if chain, _, err := s.router.Resolve(s.defaultMode(), "", false, router.Hint{}); err == nil {
		st.DefaultModel, st.DefaultChain = chain[0], chain
	}
	for _, m := range s.cfg.Models {
		mi := proto.ModelInfo{
			ID: m.ID, Provider: m.Provider, Name: m.Name, Tier: m.Tier,
			Tools: m.Tools, PriceIn: m.PriceIn, PriceOut: m.PriceOut,
		}
		if p, ok := s.cfg.ProviderByName(m.Provider); ok {
			mi.Group, mi.Variant = groupOf(p), p.Variant()
		}
		st.Models = append(st.Models, mi)
	}
	for _, p := range s.cfg.OrderedProviders() {
		total, avail, needs := s.router.KeyStats(p.Name)
		st.Providers = append(st.Providers, proto.ProviderInfo{
			Name: p.Name, Kind: p.Kind, NeedsKey: needs, Keys: total, KeysAvailable: avail, KeyFrom: p.KeyFrom,
		})
	}
	for k, v := range s.usage.Snapshot() {
		st.Usage[k] = proto.UsageEntry{In: v.In, Out: v.Out, Requests: v.Requests, Cost: v.Cost}
	}
	for _, sv := range s.cat.Running(r.Context()) {
		st.Servers = append(st.Servers, proto.ServerInfo{Name: sv.Name, Models: sv.Models})
	}
	if st.Servers == nil {
		st.Servers = []proto.ServerInfo{}
	}
	for _, p := range s.cfg.Presets {
		st.Presets = append(st.Presets, p.Name)
	}
	for _, m := range s.mcp.Status() {
		if m.State == mcp.StateConnected {
			st.MCP = append(st.MCP, m.Name)
		}
		info := mcpInfo(m)
		info.Tools = nil // the status is polled often: the tools are in GET /api/mcp
		st.MCPServers = append(st.MCPServers, info)
	}
	st.MCPError = s.mcp.LoadError()
	st.Skills = s.skillInfos()
	writeJSON(w, 200, st)
}

func (s *Server) workspace(requested string) string {
	if requested != "" {
		return requested
	}
	if s.cfg.Workspace != "" {
		return s.cfg.Workspace
	}
	wd, _ := os.Getwd()
	return wd
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	out := []proto.SessionInfo{}
	for _, sm := range s.store.List() {
		out = append(out, proto.SessionInfo{ID: sm.ID, Title: sm.Title, Mode: sm.Mode, Updated: sm.Updated,
			TokensIn: sm.TokensIn, TokensOut: sm.TokensOut, Cost: sm.Cost, Segment: sm.Segment})
	}
	writeJSON(w, 200, out)
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	var req proto.CreateSessionReq
	_ = readJSON(r, &req)
	mode := req.Mode
	if mode == "" {
		mode = s.defaultMode()
	}
	if _, ok := s.cfg.Modes[mode]; !ok {
		httpErr(w, 400, fmt.Sprintf("mode %q is not configured", mode))
		return
	}
	sess := s.store.Create(mode, s.workspace(req.Workspace))
	writeJSON(w, 200, sessionInfo(sess, false))
}

func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	sess, err := s.store.Get(r.PathValue("id"))
	if err != nil {
		httpErr(w, 404, err.Error())
		return
	}
	writeJSON(w, 200, sessionInfo(sess, true))
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	sess, err := s.store.Get(r.PathValue("id"))
	if err != nil {
		httpErr(w, 404, err.Error())
		return
	}
	var req proto.SettingsReq
	if err := readJSON(r, &req); err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	if req.Mode != nil {
		if _, ok := s.cfg.Modes[*req.Mode]; !ok {
			httpErr(w, 400, fmt.Sprintf("mode %q is not configured", *req.Mode))
			return
		}
	}
	if err := s.ultraSettings(sess, req); err != nil {
		httpErr(w, 409, err.Error())
		return
	}
	var members []ultra.Member
	if len(req.Team) > 0 {
		var err error
		if members, err = s.buildTeam(r.Context(), sess, req.Team); err != nil {
			httpErr(w, 400, err.Error())
			return
		}
	}
	if req.Mode != nil {
		if *req.Mode == ultra.ModeName && sess.Mode != ultra.ModeName {
			sess.PrevMode = sess.Mode
		} else if *req.Mode != ultra.ModeName && sess.Mode == ultra.ModeName {
			s.leaveUltra(sess)
		}
		sess.Mode = *req.Mode
		if sess.Mode != ultra.ModeName {
			sess.PrevMode = ""
		}
	}
	if req.Model != nil {
		if *req.Model != "" && *req.Model != "auto" {
			if _, ok := s.cfg.ModelByID(*req.Model); !ok {
				httpErr(w, 400, fmt.Sprintf("unknown model %q", *req.Model))
				return
			}
		}
		sess.Model = *req.Model
	}
	if req.Preset != nil {
		if *req.Preset != "" && s.cfg.PresetPrompt(*req.Preset) == "" {
			httpErr(w, 400, fmt.Sprintf("unknown preset %q", *req.Preset))
			return
		}
		sess.Preset = *req.Preset
	}
	if req.Agent != nil {
		sess.Agent = *req.Agent
		if !sess.Agent && sess.Mode == ultra.ModeName { // Ultra-Coding works only with the agent
			s.leaveUltra(sess)
		}
	}
	if req.Workspace != nil {
		if fi, err := os.Stat(*req.Workspace); err != nil || !fi.IsDir() {
			httpErr(w, 400, fmt.Sprintf("%q is not a folder", *req.Workspace))
			return
		}
		sess.Workspace = *req.Workspace
	}
	if len(members) > 0 && sess.Mode == ultra.ModeName { // the team the user chose with the buttons
		u := s.ultraFor(sess.ID)
		s.mu.Lock()
		u.members = members
		s.mu.Unlock()
		sess.Team = append([]string(nil), req.Team...)
	}
	_ = s.store.Save(sess)
	writeJSON(w, 200, sessionInfo(sess, false))
}

func (s *Server) handleSend(w http.ResponseWriter, r *http.Request) {
	sess, err := s.store.Get(r.PathValue("id"))
	if err != nil {
		httpErr(w, 404, err.Error())
		return
	}
	var req proto.SendReq
	if err := readJSON(r, &req); err != nil || strings.TrimSpace(req.Text) == "" {
		httpErr(w, 400, "text is required")
		return
	}
	if !sess.Run.TryLock() {
		httpErr(w, 409, "this session is already running a request")
		return
	}
	defer sess.Run.Unlock()

	out, ok := newSSE(w)
	if !ok {
		httpErr(w, 500, "streaming is not supported")
		return
	}
	approve := func(ctx context.Context, ev proto.Event) string {
		return s.waitApproval(ctx, out, ev)
	}
	if sess.Mode == ultra.ModeName && !sess.Agent { // a saved session came back without the agent
		s.leaveUltra(sess)
		out.send(proto.Event{Type: "notice", Kind: "info", Text: "Ultra-Coding works only with the agent, so the mode was switched back."})
	}
	if sess.Mode == ultra.ModeName {
		s.handleUltra(r.Context(), sess, out, req.Text)
		_ = s.store.Save(sess)
		out.send(proto.Event{Type: "done"})
		return
	}
	restoreAgent := false
	if req.AskOnly && sess.Agent { // one turn without tools: the model asks, nothing is built yet
		sess.Agent, restoreAgent = false, true
	}
	_ = s.agent.Run(r.Context(), sess, req.Text, s.set.Get().ShowThoughts, out.send, approve)
	if restoreAgent {
		sess.Agent = true
	}
	_ = s.store.Save(sess)
	out.send(proto.Event{Type: "done"})
}

func (s *Server) waitApproval(ctx context.Context, out *sse, ev proto.Event) string {
	id := randHex(6)
	ev.CallID = id
	ch := make(chan string, 1)
	s.mu.Lock()
	s.approvals[id] = ch
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.approvals, id)
		s.mu.Unlock()
	}()
	out.send(ev)
	select {
	case d := <-ch:
		return d
	case <-ctx.Done():
		return "deny"
	}
}

func (s *Server) handleApproval(w http.ResponseWriter, r *http.Request) {
	var req proto.ApprovalReq
	if err := readJSON(r, &req); err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	s.mu.Lock()
	ch := s.approvals[r.PathValue("id")]
	s.mu.Unlock()
	if ch == nil {
		httpErr(w, 404, "no such pending approval")
		return
	}
	select {
	case ch <- req.Decision:
	default:
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleCompare(w http.ResponseWriter, r *http.Request) {
	var req proto.CompareReq
	if err := readJSON(r, &req); err != nil || strings.TrimSpace(req.Text) == "" {
		httpErr(w, 400, "text is required")
		return
	}
	if len(req.Models) < 1 || len(req.Models) > 4 {
		httpErr(w, 400, "pass from 1 to 4 models")
		return
	}
	for _, id := range req.Models {
		if _, ok := s.cfg.ModelByID(id); !ok {
			httpErr(w, 400, fmt.Sprintf("unknown model %q", id))
			return
		}
	}
	out, ok := newSSE(w)
	if !ok {
		httpErr(w, 500, "streaming is not supported")
		return
	}
	var msgs []provider.Message
	if p := s.cfg.PresetPrompt(req.Preset); p != "" {
		msgs = append(msgs, provider.Message{Role: "system", Content: p})
	}
	msgs = append(msgs, provider.Message{Role: "user", Content: req.Text})

	think := s.set.Get().ShowThoughts
	var wg sync.WaitGroup
	for i, id := range req.Models {
		wg.Add(1)
		go func(slot int, id string) {
			defer wg.Done()
			_, err := s.router.Stream(r.Context(), []string{id}, provider.Request{Messages: msgs},
				func(ev provider.Event) error {
					switch ev.Kind {
					case provider.EvModel:
						out.send(proto.Event{Type: "model", Model: ev.Text, Slot: slot})
					case provider.EvText:
						out.send(proto.Event{Type: "text", Text: ev.Text, Slot: slot})
					case provider.EvThinking:
						if think {
							out.send(proto.Event{Type: "thinking", Text: ev.Text, Slot: slot})
						}
					case provider.EvNotice:
						out.send(proto.Event{Type: "notice", Kind: ev.Tag, Text: ev.Text, Slot: slot})
					case provider.EvUsage:
						out.send(proto.Event{Type: "usage", Model: ev.Text, In: ev.Usage.In, Out: ev.Usage.Out, Cost: ev.Cost, Slot: slot})
					}
					return r.Context().Err()
				})
			if err != nil && r.Context().Err() == nil {
				out.send(proto.Event{Type: "error", Kind: errKind(err), Text: err.Error(), Slot: slot})
			}
		}(i+1, id)
	}
	wg.Wait()
	out.send(proto.Event{Type: "done"})
}

func errKind(err error) string {
	if pe, ok := err.(*provider.Error); ok {
		switch {
		case pe.RateLimited:
			return "rate_limit"
		case pe.NoKey:
			return "no_key"
		}
	}
	return "provider"
}

func (s *Server) handleProcess(w http.ResponseWriter, r *http.Request) {
	name, action := r.PathValue("name"), r.PathValue("action")
	already := false
	var err error
	switch action {
	case "start":
		var req proto.ProcessReq
		_ = readJSON(r, &req) // the body is optional
		args := req.Args
		if len(args) == 0 { // /llamacpp with no path: use the one saved on the settings page
			args = s.StartArgs(name)
		}
		err = s.procs.Start(name, args)
		if errors.Is(err, runner.ErrAlready) {
			already, err = true, nil
		}
	case "stop":
		err = s.procs.Stop(name)
	default:
		httpErr(w, 400, "action must be start or stop")
		return
	}
	if err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, proto.ProcessResp{Processes: s.procs.Status(), Already: already})
}

// defaultMode is the mode new sessions start in: the one chosen on the settings page, else config.toml's.
func (s *Server) defaultMode() string {
	if m := s.set.Get().DefaultMode; m != "" {
		if _, ok := s.cfg.Modes[m]; ok {
			return m
		}
	}
	return s.cfg.DefaultMode
}

// Autostart lists the processes to start with the backend: config.toml's autostart,
// overridden per process by the settings page.
func (s *Server) Autostart() []string {
	st := s.set.Get()
	var out []string
	for _, p := range s.cfg.Processes {
		on := p.AutoStart
		if v, ok := st.Autostart[p.Name]; ok {
			on = v
		}
		if on {
			out = append(out, p.Name)
		}
	}
	return out
}

// StartArgs are the arguments saved for a process on the settings page.
func (s *Server) StartArgs(name string) []string {
	raw := s.set.Get().ProcessArgs[name]
	if name == "llamacpp" {
		return runner.ModelArgs(raw) // a path, org/repo or flags: the right flag is chosen here
	}
	return strings.Fields(raw)
}
