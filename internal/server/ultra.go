package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"relay/internal/config"
	"relay/internal/proto"
	"relay/internal/provider"
	"relay/internal/router"
	"relay/internal/session"
	"relay/internal/tools"
	"relay/internal/ultra"
)

// ultraRun is what the server remembers about Ultra-Coding in one session: the team the user chose
// and, while a request runs, the working team.
type ultraRun struct {
	members []ultra.Member
	team    *ultra.Team
}

func (s *Server) ultraFor(id string) *ultraRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.ultras[id]
	if u == nil {
		u = &ultraRun{}
		s.ultras[id] = u
	}
	return u
}

// promptFile reads an editable prompt from <home>/prompts, or returns the default.
func (s *Server) promptFile(name, def string) string {
	if s.home == "" {
		return def
	}
	b, err := os.ReadFile(filepath.Join(config.PromptsDir(s.home), name))
	if err != nil || strings.TrimSpace(string(b)) == "" {
		return def
	}
	return string(b)
}

// promptFileTest reads any file of the Relay folder (used by tests).
func (s *Server) promptFileTest(rel string) string {
	b, err := os.ReadFile(filepath.Join(s.home, filepath.FromSlash(rel)))
	if err != nil {
		return ""
	}
	return string(b)
}

// teamTools and teamPrompt are the hooks of the agent: only a session that has a working team has them.
func (s *Server) workingTeam(sess *session.Session) *ultra.Team {
	if sess.Mode != ultra.ModeName {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if u := s.ultras[sess.ID]; u != nil {
		return u.team
	}
	return nil
}

func (s *Server) teamTools(sess *session.Session) []tools.Tool {
	if team := s.workingTeam(sess); team != nil {
		return team.Tools()
	}
	return nil
}

func (s *Server) teamPrompt(sess *session.Session) string {
	if team := s.workingTeam(sess); team != nil {
		return ultra.LeaderPrompt(s.promptFile("ultra-leader.md", ultra.DefaultLeaderPrompt), team)
	}
	return ""
}

// ultraCandidates lists the models that can join a team: what the providers really have, with the
// price from config.toml when the same model is described there. Nothing is ranked.
func (s *Server) ultraCandidates(ctx context.Context) []ultra.Candidate {
	snap := s.cat.Get(ctx, false)
	var out []ultra.Candidate
	for _, m := range s.modelList(snap).Models {
		c := ultra.Candidate{ID: m.ID, Provider: m.Provider, Name: m.Name, Local: m.Kind == "local",
			PriceIn: m.PriceIn, PriceOut: m.PriceOut, Available: true}
		if c.PriceIn == 0 && c.PriceOut == 0 {
			for _, cm := range s.cfg.Models {
				if cm.Provider == m.Provider && normModel(cm.Name) == normModel(m.Name) {
					c.PriceIn, c.PriceOut = cm.PriceIn, cm.PriceOut
					break
				}
			}
		}
		if total, avail, needs := s.router.KeyStats(c.Provider); needs && (total == 0 || avail == 0) {
			c.Available, c.Why = false, "the provider has no usable key"
		}
		out = append(out, c)
	}
	return out
}

func normModel(name string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ":latest")
}

// ultraLeader is the model that will lead: the one the user chose, or the first of the chain of the mode.
func (s *Server) ultraLeader(sess *session.Session) (string, error) {
	chain, _, err := s.router.Resolve(ultra.ModeName, sess.Model, true, router.Hint{Agent: true})
	if err != nil {
		return "", err
	}
	if len(chain) == 0 {
		return "", errors.New("no model is available to lead the team")
	}
	return chain[0], nil
}

// handleUltraInfo gives the interface what it needs to let the user choose the team with buttons.
func (s *Server) handleUltraInfo(w http.ResponseWriter, r *http.Request) {
	sess, err := s.store.Get(r.PathValue("id"))
	if err != nil {
		httpErr(w, 404, err.Error())
		return
	}
	leader, _ := s.ultraLeader(sess)
	info := proto.UltraInfo{Leader: leader, Min: ultra.MinTeam, Max: s.cfg.Ultra.MaxTeam, // members, the leader not counted
		 Models: []proto.UltraModel{}}
	for _, c := range s.ultraCandidates(r.Context()) {
		if c.ID == leader {
			continue
		}
		kind := "cloud"
		if c.Local {
			kind = "local"
		}
		info.Models = append(info.Models, proto.UltraModel{ID: c.ID, Provider: c.Provider, Name: c.Name, Kind: kind,
			Cost: c.CostClass().String(), Available: c.Available, Why: c.Why})
	}
	writeJSON(w, 200, info)
}

// buildTeam checks the models that the user chose and makes the members of the team.
func (s *Server) buildTeam(ctx context.Context, sess *session.Session, ids []string) ([]ultra.Member, error) {
	max := s.cfg.Ultra.MaxTeam
	if len(ids) < ultra.MinTeam || len(ids) > max {
		return nil, fmt.Errorf("a team has %d to %d models besides the leader", ultra.MinTeam, max)
	}
	leader, err := s.ultraLeader(sess)
	if err != nil {
		return nil, err
	}
	by := map[string]ultra.Candidate{}
	for _, c := range s.ultraCandidates(ctx) {
		by[c.ID] = c
	}
	seen := map[string]bool{}
	var out []ultra.Member
	for _, id := range ids {
		id = strings.TrimSpace(id)
		switch c, ok := by[id]; {
		case id == leader:
			return nil, fmt.Errorf("%s is the leader: choose another model for the team", id)
		case seen[id]:
			return nil, fmt.Errorf("%s is chosen twice", id)
		case !ok:
			return nil, fmt.Errorf("%s is not in the list of /models", id)
		case !c.Available:
			return nil, fmt.Errorf("%s cannot be used now: %s", id, c.Why)
		default:
			seen[id] = true
			out = append(out, ultra.Member{Candidate: c})
		}
	}
	return out, nil
}

func (s *Server) ultraLimits() ultra.Limits {
	u := s.cfg.Ultra
	lim := ultra.DefaultLimits()
	lim.MaxDelegations, lim.MaxParallel, lim.MaxTokens = u.MaxDelegations, u.MaxParallel, u.MaxTokens
	lim.Timeout = time.Duration(u.TimeoutMinutes) * time.Minute
	if u.BudgetUSD != nil {
		lim.MaxCostUSD = *u.BudgetUSD
	}
	return lim
}

// teamCaller asks one model of the team. A member gets a system prompt and one task, no tools.
func (s *Server) teamCaller() ultra.Caller {
	return func(ctx context.Context, id, system, user string) (ultra.CallResult, error) {
		req := provider.Request{
			Messages:  []provider.Message{{Role: "system", Content: system}, {Role: "user", Content: user}},
			MaxTokens: s.ultraLimits().MaxOutputTokens,
		}
		var res ultra.CallResult
		var text strings.Builder
		_, err := s.router.Stream(ctx, []string{id}, req, func(ev provider.Event) error {
			switch ev.Kind {
			case provider.EvText:
				text.WriteString(ev.Text)
			case provider.EvUsage:
				res.In, res.Out, res.Cost = ev.Usage.In, ev.Usage.Out, ev.Cost
			}
			return ctx.Err()
		})
		res.Text = text.String()
		return res, err
	}
}

// teamNudge reminds a leader that has not used the team (see agent.BeforeFinish).
func (s *Server) teamNudge(sess *session.Session) string {
	if team := s.workingTeam(sess); team != nil {
		return team.Nudge()
	}
	return ""
}

func teamNotice(out *sse, text string) {
	out.send(proto.Event{Type: "notice", Kind: "team", Text: text})
}

// membersFor returns the team of the session: the one in memory, or the one saved with the session.
func (s *Server) membersFor(ctx context.Context, sess *session.Session, u *ultraRun) []ultra.Member {
	s.mu.Lock()
	m := u.members
	s.mu.Unlock()
	if len(m) > 0 || len(sess.Team) == 0 {
		return m
	}
	m, err := s.buildTeam(ctx, sess, sess.Team)
	if err != nil {
		return nil
	}
	s.mu.Lock()
	u.members = m
	s.mu.Unlock()
	return m
}

// handleUltra serves one message of the user in Ultra-Coding: the Team Leader (the model the user
// chose) runs the task with the team that the user chose when the mode was switched on.
func (s *Server) handleUltra(ctx context.Context, sess *session.Session, out *sse, text string) {
	u := s.ultraFor(sess.ID)
	members := s.membersFor(ctx, sess, u)
	if len(members) == 0 {
		teamNotice(out, "Status: No team yet")
		teamNotice(out, "Choose the models of the team first: type /team.")
		return
	}
	s.runUltraTeam(ctx, sess, out, u, members, text)
}

func (s *Server) runUltraTeam(ctx context.Context, sess *session.Session, out *sse, u *ultraRun, members []ultra.Member, task string) {
	leader, err := s.ultraLeader(sess)
	if err != nil {
		out.send(proto.Event{Type: "error", Kind: "internal", Text: err.Error()})
		return
	}
	var team []ultra.Member
	for _, m := range members {
		if m.ID == leader { // the user made a member the leader with /models: it cannot be both
			teamNotice(out, "Note: "+m.ID+" is the leader now, so it is left out of the team. Type /team to choose again.")
			continue
		}
		team = append(team, m)
	}
	if len(team) == 0 {
		teamNotice(out, "Status: No team yet")
		teamNotice(out, "Choose the models of the team first: type /team.")
		return
	}
	lim := s.ultraLimits()
	tm := ultra.NewTeam(leader, team, lim, s.teamCaller())
	tm.MemberPrompt = s.promptFile("ultra-member.md", ultra.DefaultMemberPrompt)
	tm.Emit = out.send
	// In this mode every thought and action of the leader says which model it is (the interface
	// shows it); the members are named in the lines that the team itself sends.
	leaderEmit := func(ev proto.Event) {
		switch ev.Type {
		case "thinking", "tool_call", "tool_result":
			if ev.Model == "" {
				ev.Model = leader
			}
		}
		out.send(ev)
	}
	tm.OnUsage = func(model string, in, o int, cost float64) {
		sess.TokensIn += in
		sess.TokensOut += o
		sess.Cost += cost
		out.send(proto.Event{Type: "team_usage", Model: model, In: in, Out: o, Cost: cost})
	}
	s.mu.Lock()
	u.team = tm
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		u.team = nil
		s.mu.Unlock()
	}()

	runCtx, cancel := ctx, context.CancelFunc(func() {})
	if lim.Timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, lim.Timeout)
	}
	defer cancel()
	teamNotice(out, "Status: Planning tasks")
	approve := func(c context.Context, ev proto.Event) string { return s.waitApproval(c, out, ev) }
	_ = s.agent.Run(runCtx, sess, task, s.set.Get().ShowThoughts, leaderEmit, approve)

	status, text := tm.Report(ctx.Err() != nil)
	if status == "Completed" && runCtx.Err() != nil {
		status, text = "Partially completed", text+". The time limit of the request was reached"
	}
	teamNotice(out, "Status: "+status+" · "+text)
}

// leaveUltra puts the session back in the mode it had before Ultra-Coding.
func (s *Server) leaveUltra(sess *session.Session) {
	back := sess.PrevMode
	if _, ok := s.cfg.Modes[back]; !ok || back == ultra.ModeName {
		back = s.defaultMode()
	}
	sess.Mode, sess.PrevMode, sess.Team = back, "", nil
	s.mu.Lock()
	delete(s.ultras, sess.ID)
	s.mu.Unlock()
}

// ultraSettings checks a change of mode or agent. It returns a message when the change is refused.
// Ultra-Coding is switched on only with the agent, only when confirmed, and only with a team.
func (s *Server) ultraSettings(sess *session.Session, req proto.SettingsReq) error {
	agentAfter := sess.Agent
	if req.Agent != nil {
		agentAfter = *req.Agent
	}
	if req.Mode != nil && *req.Mode == ultra.ModeName && sess.Mode != ultra.ModeName {
		if !agentAfter {
			return errors.New("Ultra-Coding works only with the agent")
		}
		if req.ConfirmUltra == nil || !*req.ConfirmUltra {
			return fmt.Errorf("Ultra-Coding must be confirmed. %s", proto.UltraWarning)
		}
		if len(req.Team) == 0 {
			return errors.New("choose the team first: the ULTRA-CODE button or /mode ultra")
		}
	}
	return nil
}
