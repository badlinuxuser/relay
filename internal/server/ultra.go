package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

// ultraLeader is the model that will lead: the one the user chose, or the default model of Relay (the first of its chain).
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
	lim.MaxRetries = u.MaxRetries
	lim.RetryBackoff = time.Duration(u.RetryBackoffSeconds) * time.Second
	if u.BudgetUSD != nil {
		lim.MaxCostUSD = *u.BudgetUSD
	}
	return lim
}

// teamCaller runs each selected team model as an isolated Relay Agent with workspace tools and Skills.
func (s *Server) teamCaller(parent *session.Session, out *sse) ultra.Caller {
	var parentUsageMu sync.Mutex
	return func(ctx context.Context, id, system, user string) (ultra.CallResult, error) {
		// Each member gets its own Agent session and the same workspace, installed Skills,
		// file tools, builder tools and connected MCP tools as a normal Relay Agent.
		// TeamTools are deliberately removed so workers cannot recursively delegate.
		child := &session.Session{
			ID: "ultra-member-" + randHex(8), Title: "UltraCode member",
			Mode: ultra.ModeName, Model: id, Preset: parent.Preset,
			Agent: true, TeamMember: true, Workspace: parent.Workspace,
			AutoTools: map[string]bool{}, Messages: []provider.Message{},
		}
		memberAgent := *s.agent
		memberAgent.TeamTools = nil
		memberAgent.BeforeFinish = nil
		memberAgent.TeamPrompt = func(*session.Session) string {
			return system + "\n\nYou are operating as an independent Relay Agent worker. Complete the assigned deliverable using the available tools. Do not delegate or address the user."
		}

		var res ultra.CallResult
		showThoughts := s.set.Get().ShowThoughts
		emit := func(ev proto.Event) {
			switch ev.Type {
			case "approval", "auth":
				ev.Model = id
				out.send(ev)
			case "thinking":
				if showThoughts {
					ev.Model = id
					out.send(ev)
				}
			case "tool_call":
				detail := ev.Desc
				if detail == "" {
					detail = ev.Tool
				}
				out.send(proto.Event{Type: "team_activity", Kind: "working", Model: id, Text: detail})
			case "tool_result":
				kind := "result"
				if ev.IsError {
					kind = "failed"
				}
				detail := ev.Result
				if len(detail) > 180 {
					detail = detail[:180] + "…"
				}
				out.send(proto.Event{Type: "team_activity", Kind: kind, Model: id, Text: ev.Tool + ": " + detail})
			case "usage":
				res.In += ev.In
				res.Out += ev.Out
				res.Cost += ev.Cost
				contextSize := ev.Context
				if contextSize == 0 {
					contextSize = ev.In
				}
				if contextSize > 0 {
					parentUsageMu.Lock()
					parent.LastIn = contextSize
					parentUsageMu.Unlock()
				}
				// Stream member usage immediately; Team.OnUsage only persists aggregate totals.
				out.send(proto.Event{Type: "team_usage", Model: id, In: ev.In, Out: ev.Out, Cost: ev.Cost, Context: ev.Context})
			case "notice":
				// Keep worker notices internal; task/call/result events are shown separately.
			case "error":
				// The caller returns the concrete error to the team coordinator; do not leak
				// a worker's intermediate model text into the user's final answer.
			}
		}
		approve := func(c context.Context, ev proto.Event) string {
			ev.Model = id
			return s.waitApproval(c, out, ev)
		}
		err := memberAgent.Run(ctx, child, user, showThoughts, emit, approve)
		if err != nil {
			return res, fmt.Errorf("member Agent %s failed: %w", id, err)
		}
		if child.CancelReason != "" {
			return res, fmt.Errorf("member Agent %s stopped: %s", id, child.CancelReason)
		}
		if child.Cancelled {
			return res, fmt.Errorf("member Agent %s was cancelled by an approval decision", id)
		}
		for i := len(child.Messages) - 1; i >= 0; i-- {
			msg := child.Messages[i]
			if msg.Role == "assistant" && len(msg.ToolCalls) == 0 && strings.TrimSpace(msg.Content) != "" {
				res.Text = strings.TrimSpace(msg.Content)
				break
			}
		}
		if strings.TrimSpace(res.Text) == "" {
			return res, fmt.Errorf("member Agent %s finished without a final answer", id)
		}
		return res, nil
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

// ultraPlan writes a readable, append-only execution log to PLAN.md in the session workspace.
func ultraPlan(sess *session.Session, task string) (func(string), error) {
	workspace := strings.TrimSpace(sess.Workspace)
	if workspace == "" {
		return nil, errors.New("UltraCode has no workspace for PLAN.md")
	}
	if fi, err := os.Stat(workspace); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("UltraCode workspace is not a directory: %s", workspace)
	}
	path := filepath.Join(workspace, "PLAN.md")
	var mu sync.Mutex
	// Keep the project plan durable across requests. A new task gets its own section;
	// existing plans and earlier execution logs are never overwritten.
	content := "# UltraCode project plan\\n\\n" +
		"## Task: " + strings.TrimSpace(task) + "\\n\\n" +
		"### Leader plan\\n\\n" +
		"_The leader records only the plan or changes needed for this task._\\n\\n" +
		"### Execution log\\n\\n" +
		"- Team run started; awaiting leader plan and delegation\\n"
	if existing, err := os.ReadFile(path); err == nil {
		current := string(existing)
		taskHeading := "## Task: " + strings.TrimSpace(task) + "\\n"
		if strings.Contains(current, taskHeading) {
			content = strings.TrimRight(current, "\\n") + "\\n- Retry/continuation started: " + time.Now().Format(time.RFC3339) + "\\n"
		} else {
			content = strings.TrimRight(current, "\\n") + "\\n\\n---\\n\\n" + content
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("cannot read existing PLAN.md: %w", err)
	}
	write := func(line string) {
		mu.Lock()
		defer mu.Unlock()
		current, err := os.ReadFile(path)
		if err != nil {
			return
		}
		updated := strings.TrimRight(string(current), "\\n") + "\\n- " + strings.TrimSpace(line) + "\\n"
		_ = os.WriteFile(path, []byte(updated), 0600)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		return nil, fmt.Errorf("cannot update PLAN.md: %w", err)
	}
	return write, nil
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
	planPath := filepath.Join(sess.Workspace, "PLAN.md")
	existingPlan, readPlanErr := os.ReadFile(planPath)
	planExisted := readPlanErr == nil
	planHasTask := planExisted && strings.Contains(string(existingPlan), "## Task: "+strings.TrimSpace(task)+"\n")
	planWrite, planErr := ultraPlan(sess, task)
	if planErr != nil {
		out.send(proto.Event{Type: "error", Kind: "team", Text: "UltraCode could not update PLAN.md: " + planErr.Error()})
		return
	}
	planAction := "Created PLAN.md"
	if planHasTask {
		planAction = "Resumed the existing task section in PLAN.md"
	} else if planExisted {
		planAction = "Reused existing PLAN.md and added a separate section for this task"
	}
	out.send(proto.Event{Type: "team_activity", Kind: "plan", Text: planAction + " in " + sess.Workspace + "."})
	lim := s.ultraLimits()
	tm := ultra.NewTeam(leader, team, lim, s.teamCaller(sess, out))
	for _, member := range team {
		out.send(proto.Event{Type: "team_activity", Kind: "member", Model: member.ID, Text: "NOT ASSIGNED"})
	}
	tm.MemberPrompt = s.promptFile("ultra-member.md", ultra.DefaultMemberPrompt)
	tm.OnActivity = func(kind, model, detail string) {
		out.send(proto.Event{Type: "team_activity", Kind: kind, Model: model, Text: detail})
		planWrite(strings.ToUpper(kind) + " · " + model + " · " + detail)
	}
	// Member answers and internal coordination are consumed by the leader, never streamed to the user.
	tm.Emit = nil
	// Ultra-Coding is quiet while the team works. Keep only interaction events that require
	// the user's attention; all model narration, plans, tool chatter and intermediate text stay internal.
	showThoughts := s.set.Get().ShowThoughts
	leaderEmit := func(ev proto.Event) {
		switch ev.Type {
		case "approval", "auth":
			out.send(ev)
		case "model", "usage":
			if ev.Type == "usage" && ev.Context == 0 {
				ev.Context = ev.In
			}
			out.send(ev)
		case "thinking":
			// Reasoning is a separate event, never part of the answer. Respect the
			// user's global thoughts setting while keeping team activity visible.
			if showThoughts {
				if ev.Model == "" {
					ev.Model = leader
				}
				out.send(ev)
			}
		case "tool_call":
			switch ev.Tool {
			case "team_delegate", "team_delegate_parallel":
				var payload struct {
					Member string `json:"member"`
					Task   string `json:"task"`
					Tasks  []struct {
						Member string `json:"member"`
						Task   string `json:"task"`
					} `json:"tasks"`
				}
				_ = json.Unmarshal([]byte(ev.Args), &payload)
				if len(payload.Tasks) > 0 {
					for _, item := range payload.Tasks {
						detail := item.Member + " · " + item.Task
						out.send(proto.Event{Type: "team_activity", Kind: "task", Model: item.Member, Text: item.Task})
						planWrite("TASK assigned to " + detail)
					}
				} else if payload.Member != "" {
					out.send(proto.Event{Type: "team_activity", Kind: "task", Model: payload.Member, Text: payload.Task})
					planWrite("TASK assigned to " + payload.Member + " · " + payload.Task)
				}
			case "team_roster":
				// just the leader checking its own team state: not worth a line in the feed
			default:
				// The leader's own work between delegations (reading or editing files, running a
				// command, ...) used to stay fully silent until the next delegation, which looked like
				// nothing was happening. Show it live, the same way a member's call is shown.
				detail := ev.Desc
				if detail == "" {
					detail = ev.Tool
				}
				out.send(proto.Event{Type: "team_activity", Kind: "working", Model: leader, Text: detail})
				planWrite("WORKING · " + leader + " · " + detail)
			}
		}
	}
	tm.OnUsage = func(model string, in, o int, cost float64) {
		sess.TokensIn += in
		sess.TokensOut += o
		sess.Cost += cost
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
	approve := func(c context.Context, ev proto.Event) string { return s.waitApproval(c, out, ev) }
	messageStart := len(sess.Messages)
	runErr := s.agent.Run(runCtx, sess, task, showThoughts, leaderEmit, approve)

	status, reportText := tm.Report(ctx.Err() != nil || errors.Is(runErr, context.Canceled))
	usage := tm.Usage()
	if usage.Failed == 0 && runErr == nil && runCtx.Err() == nil {
		out.send(proto.Event{Type: "team_activity", Kind: "review", Text: "Leader is checking returned work and assembling the final result."})
		planWrite("REVIEW · leader is checking member results and integrating the solution")
	}
	if sess.Cancelled && usage.Failed == 0 && usage.BudgetHit == "" {
		status = "Stopped"
	}
	var finalContent, failureText string
	if runErr == nil && runCtx.Err() == nil && !sess.Cancelled && status == "Completed" && usage.Delegations > 0 {
		// Only the last assistant message without tool calls is the user-facing final answer.
		for i := len(sess.Messages) - 1; i >= messageStart; i-- {
			msg := sess.Messages[i]
			if msg.Role == "assistant" && len(msg.ToolCalls) == 0 && strings.TrimSpace(msg.Content) != "" {
				finalContent = msg.Content
				out.send(proto.Event{Type: "text", Text: finalContent})
				break
			}
		}
	}
	if usage.Failed > 0 {
		failureText = "UltraCode stopped because a required team member failed. " + reportText + ". The leader did not replace that member or continue with a smaller team."
	} else if len(tm.MissingMembers()) > 0 {
		failureText = "UltraCode did not complete with the full selected team: some selected members did not return a successful result. " + reportText + ". The leader must explain why those members were not used; the run is partially completed."
	} else if sess.CancelReason != "" {
		failureText = "UltraCode stopped because a required operation failed: " + sess.CancelReason + ". " + reportText
	} else if usage.BudgetHit != "" {
		failureText = "UltraCode stopped because the team limit was reached: " + usage.BudgetHit + ". " + reportText + ". The leader did not continue alone."
	} else if sess.Cancelled {
		failureText = "Ultra-Coding stopped before completion because an action was cancelled or a required team operation failed."
	} else if usage.Delegations == 0 && runErr == nil {
		failureText = "Ultra-Coding stopped: the leader did not delegate the task to the selected team."
	} else if runErr != nil && ctx.Err() == nil {
		failureText = "Ultra-Coding stopped before the team could complete its review. Check the leader model or provider and try again."
	} else if runErr == nil && status == "Completed" && finalContent == "" {
		status = "Partially completed"
		failureText = "Ultra-Coding stopped: the leader did not produce a final integrated answer after reviewing the team."
	}
	if runErr != nil && status == "Completed" {
		status = "Partially completed"
	}
	if failureText != "" {
		failureCause := failureText
		planWrite("FAILED · " + failureCause)
		// Give the Team Leader one final, tool-free turn to explain the interruption.
		// This is an explanation only: it cannot resume work, call tools, or impersonate
		// a failed member. Use a short fallback only if the leader cannot answer.
		if ctx.Err() == nil {
			if explanation := s.explainUltraFailure(ctx, sess, leader, task, failureCause, reportText, out); explanation != "" {
				failureText = explanation
				out.send(proto.Event{Type: "text", Text: explanation})
				planWrite("LEADER EXPLANATION · " + explanation)
			} else {
				failureText = "UltraCode остановился, но лидер не смог объяснить причину сбоя. Проверьте доступность лидирующей модели; подробности выполнения сохранены в PLAN.md."
				out.send(proto.Event{Type: "error", Kind: "team", Text: failureText})
			}
		} else {
			out.send(proto.Event{Type: "error", Kind: "team", Text: failureText})
		}
	} else if status == "Completed" {
		planWrite("COMPLETED · team results reviewed and integrated")
	}

	// Do not persist internal leader drafts, tool calls, tool results or member transcripts in
	// the conversation. Keep only the user's task and the final answer (or the stop notice).
	sess.Messages = compactUltraMessages(sess.Messages, messageStart, finalContent, failureText)
	if status == "Completed" && runCtx.Err() != nil {
		status = "Partially completed"
	}
	if status == "Completed" {
		teamNotice(out, "Status: Completed · Team results reviewed and assembled")
	} else {
		teamNotice(out, "Status: "+status)
	}
}

// explainUltraFailure asks the selected Team Leader to explain why the run stopped.
// It runs a separate, single-turn, tool-free Agent request with no team tools or project context.
// If the leader/provider cannot answer, the caller keeps the deterministic fallback message.
func (s *Server) explainUltraFailure(ctx context.Context, parent *session.Session, leader, task, fallback, report string, out *sse) string {
	if s.agent == nil || strings.TrimSpace(leader) == "" || ctx.Err() != nil {
		return ""
	}
	prompt := ultraFailurePrompt(task, fallback, report)

	explainSession := &session.Session{
		ID: "ultra-explain-" + randHex(8), Title: "Explain UltraCode interruption",
		Mode: parent.Mode, Model: leader, Preset: parent.Preset,
		Agent: false, TeamMember: true, Workspace: parent.Workspace,
		AutoTools: map[string]bool{},
		Messages:  []provider.Message{},
	}
	explainAgent := *s.agent
	explainAgent.Extra = nil
	explainAgent.Skills = nil
	explainAgent.Auth = nil
	explainAgent.Suggest = nil
	explainAgent.TeamTools = nil
	explainAgent.TeamPrompt = nil
	explainAgent.FileTools = nil
	explainAgent.BeforeFinish = nil

	var answer strings.Builder
	err := explainAgent.Run(ctx, explainSession, prompt, false, func(ev proto.Event) {
		switch ev.Type {
		case "text":
			answer.WriteString(ev.Text)
		case "usage":
			parent.TokensIn += ev.In
			parent.TokensOut += ev.Out
			parent.Cost += ev.Cost
			if ev.Context > 0 {
				parent.LastIn = ev.Context
			} else if ev.In > 0 {
				parent.LastIn = ev.In
			}
			ev.Model = leader
			out.send(ev)
		}
	}, func(context.Context, proto.Event) string { return "deny" })
	if err != nil || ctx.Err() != nil {
		return ""
	}
	result := strings.TrimSpace(answer.String())
	if result == "" {
		return ""
	}
	return result
}

// ultraFailurePrompt builds a bounded, explanation-only request for the Team Leader.
func ultraFailurePrompt(task, failure, report string) string {
	const maxDetail = 3500
	details := strings.TrimSpace(failure + "\n\nTeam execution report:\n" + report)
	if len(details) > maxDetail {
		details = details[:maxDetail] + "…"
	}
	return "The UltraCode team execution has already stopped. Explain the interruption to the user in clear, concise Russian (reply in the user's language if it is not Russian). " +
		"This is an explanation-only turn. Do not retry the task, delegate, use tools, propose extensions, or claim that unfinished work is complete. " +
		"State which part failed, the concrete reason if known, what was completed if the report proves it, and what remains unfinished. " +
		"If the exact cause is unavailable, say that it could not be determined; do not guess. Keep the answer user-facing and avoid internal stack traces or raw technical dumps.\n\n" +
		"User's original task:\n" + task + "\n\nStop reason and evidence:\n" + details
}

// compactUltraMessages keeps the visible conversation clean after the agent has used internal
// tool calls and team transcripts. The original user task and only the final response (or stop
// notice) remain in the persisted history.
func compactUltraMessages(messages []provider.Message, start int, final, failure string) []provider.Message {
	if start < 0 || start >= len(messages) {
		return messages
	}
	clean := append([]provider.Message(nil), messages[:start]...)
	clean = append(clean, messages[start])
	if final != "" {
		clean = append(clean, provider.Message{Role: "assistant", Content: final})
	} else if failure != "" {
		clean = append(clean, provider.Message{Role: "assistant", Content: failure})
	}
	return clean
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
			return errors.New("choose the team first: the ULTRA-CODE button or /mode ultracode")
		}
	}
	return nil
}
