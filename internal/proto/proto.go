// Package proto описывает протокол между бэкендом (процесс `relay daemon`) и интерфейсами.
// Транспорт: HTTP + JSON, потоковые ответы через Server-Sent Events.
package proto

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"time"

	"relay/internal/provider"
	"relay/internal/settings"
)

const Version = "0.5.4"

// UltraWarning is shown before Ultra-Coding is switched on.
const UltraWarning = "Ultra-Coding sends one task to several models at once and the leader reads all of their answers. " +
	"It can use many more tokens, and money with paid models, than an ordinary request. " +
	"Every model of the team is approved by you and the team has a budget, but the costs are real."

// Event это одно событие потока выполнения (SSE: "data: <json>").
//
// Type:
//
//	model        начал отвечать модель Model
//	text         фрагмент ответа в Text
//	thinking     фрагмент рассуждений модели в Text (не часть ответа; приходит, только если включено в настройках)
//	notice       служебное сообщение (Kind: fallback | rate_limit | key_switch | info | team; team: Text is "Status: ...", "Working: ..." or a line of the Ultra-Coding dialogue)
//	team_usage   расход токенов и стоимость моделей команды Ultra-Coding (In, Out, Cost, Model); Context — размер последнего запроса модели
//	tool_call    агент вызывает инструмент Tool (Args, Desc)
//	approval     нужно подтверждение действия; CallID это id для POST /api/approvals/{id}
//	question     модель просит уточнение; Args содержит question/options/allow_other, ответ возвращается через тот же endpoint
//	progress     инструмент Tool сообщает, что делает: Text это подпись, Stage из Stages это шаг
//	auth         агент ждёт, пока пользователь войдёт в сервис Tool (коннектор): Text это адрес
//	             страницы входа, её надо открыть в браузере; перед этим отдельное approval событие подтверждает запуск OAuth
//	tool_result  результат инструмента в Result (IsError)
//	usage        расход токенов и стоимость (In, Out, Cost)
//	error        ошибка в Text (Kind: rate_limit | provider | internal)
//	done         выполнение завершено
type Event struct {
	Type    string  `json:"type"`
	Text    string  `json:"text,omitempty"`
	Model   string  `json:"model,omitempty"`
	Tool    string  `json:"tool,omitempty"`
	CallID  string  `json:"call_id,omitempty"`
	Args    string  `json:"args,omitempty"`
	Desc    string  `json:"desc,omitempty"`
	Result  string  `json:"result,omitempty"`
	IsError bool    `json:"is_error,omitempty"`
	In      int     `json:"in,omitempty"`
	Out     int     `json:"out,omitempty"`
	Context int     `json:"context,omitempty"`
	Cost    float64 `json:"cost,omitempty"`
	Kind    string  `json:"kind,omitempty"`
	Slot    int     `json:"slot,omitempty"` // режим сравнения: номер модели, начиная с 1
	Step    int     `json:"step,omitempty"`
	Stage   int     `json:"stage,omitempty"`  // progress: the stage of a long job, from 1
	Stages  int     `json:"stages,omitempty"` // progress: how many stages the job has
}

// DaemonInfo лежит в <home>/daemon.json, по нему интерфейсы находят бэкенд.
type DaemonInfo struct {
	Addr    string `json:"addr"`
	Token   string `json:"token"`
	PID     int    `json:"pid"`
	BuildID string `json:"build_id,omitempty"` // binary fingerprint; detects rebuilds that keep the same release version
}

// ExecutableBuildID returns a SHA-256 fingerprint of the running executable. The daemon stores
// this when it starts; a newly installed binary compares it on Connect, so rebuilding the same
// semantic version still restarts the old daemon and loads new embedded assets/config code.
func ExecutableBuildID() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

type SessionInfo struct {
	ID        string             `json:"id"`
	Title     string             `json:"title"`
	Mode      string             `json:"mode"`
	Model     string             `json:"model"`
	Preset    string             `json:"preset"`
	Agent     bool               `json:"agent"`
	Workspace string             `json:"workspace"`
	Updated   time.Time          `json:"updated"`
	Team      []string           `json:"team,omitempty"`
	Messages  []provider.Message `json:"messages,omitempty"`
	// Spent in this session.
	TokensIn  int     `json:"tokens_in"`
	TokensOut int     `json:"tokens_out"`
	Cost      float64 `json:"cost"`
	// Context is the prompt size of the newest request: what the conversation weighs now.
	// TokensIn adds up the prompts of all requests, and every request sends the whole history again.
	Context int `json:"context"`
	// Segment: how many times the context was handed over to a new internal session (0 = never).
	// It is one session for the user either way.
	Segment int `json:"segment,omitempty"`
}

type CreateSessionReq struct {
	Mode      string `json:"mode"`
	Workspace string `json:"workspace"`
}

// SettingsReq: nil-поля не меняются.
type SettingsReq struct {
	Mode   *string `json:"mode,omitempty"`
	Model  *string `json:"model,omitempty"`
	Preset *string `json:"preset,omitempty"`
	Agent  *bool   `json:"agent,omitempty"`
	// ConfirmUltra: the user read the warning and confirms that Ultra-Coding is switched on (mode "ultra").
	ConfirmUltra *bool `json:"confirm_ultra,omitempty"`
	// Team: the ids of the members of the Ultra-Coding team (the leader is not in it), chosen by the
	// user. Needed to switch the mode on; sending it while the mode is on changes the team.
	Team []string `json:"team,omitempty"`
	// Workspace: the folder the agent works in (a resumed session moves to the current one).
	Workspace *string `json:"workspace,omitempty"`
}

// UltraModel is a model that can be chosen for the Ultra-Coding team.
type UltraModel struct {
	ID        string `json:"id"`
	Provider  string `json:"provider"`
	Name      string `json:"name"`
	Kind      string `json:"kind"` // local | cloud
	Cost      string `json:"cost"` // free | paid | price unknown
	Available bool   `json:"available"`
	Why       string `json:"why,omitempty"` // why it is not available
}

// UltraInfo is what the interface needs to let the user choose a team: the leader (the model the
// user chose, or the first of the mode's chain) and the models that can be members.
type UltraInfo struct {
	Leader string       `json:"leader"`
	Min    int          `json:"min"` // members, the leader not counted
	Max    int          `json:"max"`
	Models []UltraModel `json:"models"`
}

type SendReq struct {
	Text string `json:"text"`
	// AskOnly: this one turn is answered without tools, even with the agent on (the agent is
	// switched back on after it). Used by the "Writing the tools or skills" button, so that the
	// model asks which tool or skill the user wants before it does anything.
	AskOnly bool `json:"ask_only,omitempty"`
}

type CompareReq struct {
	Text   string   `json:"text"`
	Models []string `json:"models"`
	Preset string   `json:"preset"`
}

type ApprovalReq struct {
	Decision string `json:"decision"` // approval: allow | always | deny; question: answer_index:<n> | answer_text:<text> | skip
}

type ModelInfo struct {
	ID       string  `json:"id"`
	Provider string  `json:"provider"`
	Name     string  `json:"name"`
	Tier     string  `json:"tier"`
	Tools    bool    `json:"tools"`
	PriceIn  float64 `json:"price_in"`
	PriceOut float64 `json:"price_out"`
	// Kind: local (runs on this computer) | cloud. Listed: the model was found in the
	// provider's own model list (otherwise it comes from config.toml).
	Kind   string `json:"kind,omitempty"`
	Listed bool   `json:"listed,omitempty"`
	// Group is what the model is listed under when that is not Provider (opencode-go models are
	// listed under "opencode"); Variant marks them inside the group ("go"). Both empty otherwise.
	Group   string `json:"group,omitempty"`
	Variant string `json:"variant,omitempty"`
}

// ModelsProvider tells how fetching the model list of one provider went.
type ModelsProvider struct {
	Name    string `json:"name"`
	Count   int    `json:"count"`
	Local   bool   `json:"local,omitempty"`   // a server on this computer
	Skipped string `json:"skipped,omitempty"` // "no key" | "disabled"
	Stale   bool   `json:"stale,omitempty"`   // last known model list is used after a temporary outage
	Error   string `json:"error,omitempty"`
}

// ModelsResp is the answer of GET /api/models: every model the user can pick.
type ModelsResp struct {
	Models    []ModelInfo      `json:"models"`
	Providers []ModelsProvider `json:"providers"`
}

type ProviderInfo struct {
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	NeedsKey      bool   `json:"needs_key"`
	Keys          int    `json:"keys"`
	KeysAvailable int    `json:"keys_available"`
	// KeyFrom: this provider uses the keys of another one (ollama-cloud uses ollama's).
	KeyFrom string `json:"key_from,omitempty"`
}

// KeyEntry это сохранённый ключ в безопасном виде (последние 4 символа).
type KeyEntry struct {
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
	Hint  string `json:"hint"`
}

type EnvKey struct {
	Name string `json:"name"`
	Set  bool   `json:"set"`
}

type ProviderKeys struct {
	Name      string     `json:"name"`
	Kind      string     `json:"kind"`
	NeedsKey  bool       `json:"needs_key"`
	Stored    []KeyEntry `json:"stored"`
	Env       []EnvKey   `json:"env,omitempty"`
	Total     int        `json:"total"`
	Available int        `json:"available"`
	// KeyOptional: the provider works without a key, but a key unlocks more (Ollama: cloud models).
	KeyOptional bool `json:"key_optional,omitempty"`
	// Group: official | external | local (the keys page lists them in this order).
	Group string `json:"group,omitempty"`
	// Members: the providers shown on this card (its own name first), when more than one: opencode + opencode-go.
	Members []string `json:"members,omitempty"`
}

type KeysResp struct {
	Providers []ProviderKeys `json:"providers"`
}

type AddKeyReq struct {
	Provider string `json:"provider"`
	Key      string `json:"key"`
	Label    string `json:"label"`
}

// ModeInfo is a depth of thinking. Effort is the reasoning level asked from providers that have the
// setting; MaxSteps is the budget of steps of the agent. A mode does not choose a model.
type ModeInfo struct {
	Name     string `json:"name"`
	Effort   string `json:"effort"`
	MaxSteps int    `json:"max_steps"`
}

// ProcessReq is the optional body of POST /api/processes/{name}/start.
type ProcessReq struct {
	// Args are added to the arguments from config.toml (for llama.cpp: ["-m", "model.gguf"]).
	Args []string `json:"args,omitempty"`
}

// ProcessResp is the answer of POST /api/processes/{name}/{start|stop}.
type ProcessResp struct {
	Processes []ProcInfo `json:"processes"`
	// Already: nothing was done because the server was already running (start).
	Already bool `json:"already,omitempty"`
}

type ProcInfo struct {
	Name  string `json:"name"`
	State string `json:"state"` // stopped | starting | ready | failed
	// External: the process is running but was not started by Relay (for example a
	// system-wide Ollama service). Relay uses it as is and never stops it.
	External bool     `json:"external,omitempty"`
	Error    string   `json:"error,omitempty"`
	PID      int      `json:"pid,omitempty"`
	Log      []string `json:"log,omitempty"`
}

// ServerInfo is a local model server (Ollama, llama.cpp, LM Studio, ...) that answers right now.
type ServerInfo struct {
	Name   string `json:"name"`
	Models int    `json:"models"`
}

type UsageEntry struct {
	In       int     `json:"in"`
	Out      int     `json:"out"`
	Requests int     `json:"requests"`
	Cost     float64 `json:"cost"`
}

type StatusResp struct {
	Version     string                `json:"version"`
	Workspace   string                `json:"workspace"`
	DefaultMode string                `json:"default_mode"`
	Modes       []ModeInfo            `json:"modes"`
	Models      []ModelInfo           `json:"models"`
	Providers   []ProviderInfo        `json:"providers"`
	Processes   []ProcInfo            `json:"processes"`
	Servers     []ServerInfo          `json:"servers"` // local servers that are running now
	Settings    settings.Settings     `json:"settings"`
	Usage       map[string]UsageEntry `json:"usage"`
	Presets     []string              `json:"presets"`
	MCP         []string              `json:"mcp"` // names of the connected MCP servers
	// The extensions (see GET /api/mcp and /api/skills for the full lists, with tools).
	MCPServers []MCPServerInfo `json:"mcp_servers"`
	MCPError   string          `json:"mcp_error,omitempty"` // a problem in mcp.json that is being ignored
	Skills     []SkillInfo     `json:"skills"`

	// DefaultModel is the model Relay's interface uses when none is chosen: the first one that can be
	// used now (a key present, installed). DefaultChain is it with the models to fall back to.
	DefaultModel string   `json:"default_model"`
	DefaultChain []string `json:"default_chain,omitempty"`
}

type MCPToolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Disabled    bool   `json:"disabled,omitempty"`
}

// MCPServerInfo describes one MCP server of mcp.json. State is one of configured,
// connecting, connected, needs_setup, auth_required, disconnected, error.
type MCPServerInfo struct {
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	Type          string        `json:"type"`   // stdio | http
	Target        string        `json:"target"` // the command line or the url
	Source        string        `json:"source"` // mcp.json | config.toml
	State         string        `json:"state"`
	Error         string        `json:"error,omitempty"`
	Warning       string        `json:"warning,omitempty"`
	Kind          string        `json:"kind"`  // tool | connector
	OAuth         bool          `json:"oauth"` // the entry has an "oauth" block
	OAuthProvider string        `json:"oauth_provider,omitempty"`
	SignedIn      bool          `json:"signed_in"` // there is a token
	Trusted       bool          `json:"trusted"`   // stdio: the user approved this command
	Disabled      bool          `json:"disabled,omitempty"`
	ToolCount     int           `json:"tool_count"`
	Tools         []MCPToolInfo `json:"tools,omitempty"`
}

// MCPResp is the answer of GET /api/mcp and POST /api/mcp/{id}/{action}.
type MCPResp struct {
	Servers []MCPServerInfo `json:"servers"`
	Error   string          `json:"error,omitempty"`
	Path    string          `json:"path"`
}

type SkillInfo struct {
	Name          string            `json:"name"`
	Description   string            `json:"description"`
	License       string            `json:"license,omitempty"`
	Compatibility string            `json:"compatibility,omitempty"`
	Metadata      map[string]string `json:"metadata,omitempty"`
	Path          string            `json:"path"`
	Enabled       bool              `json:"enabled"`
	Builtin       bool              `json:"builtin,omitempty"`
}

// ToolInfo is a tool that the agent has without any MCP server.
type ToolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Approval    bool   `json:"approval"` // asks the user before each use
}

// ToolsResp is the answer of GET /api/tools: what the user has, sorted into the three groups of
// /tools (built in, and local MCP servers) and /connectors (MCP servers of outside services).
type ToolsResp struct {
	Builtin    []ToolInfo      `json:"builtin"`
	Local      []MCPServerInfo `json:"local"`
	Connectors []MCPServerInfo `json:"connectors"`
	Callback   string          `json:"oauth_callback,omitempty"`
}

// AuthResp is the answer of POST /api/mcp/{id}/authorize: open URL in the browser.
type AuthResp struct {
	URL string `json:"url"`
}

type SkillProblem struct {
	Dir   string `json:"dir"`
	Error string `json:"error"`
}

// SkillsResp is the answer of GET /api/skills and POST /api/skills/{name}/{enable|disable}.
type SkillsResp struct {
	Skills   []SkillInfo    `json:"skills"`
	Problems []SkillProblem `json:"problems,omitempty"`
	Dir      string         `json:"dir"`
}

// SessionsResp is the answer of GET /api/sessions/manage: sessions with their size, for the /settings page.
type SessionRow struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Mode      string    `json:"mode"`
	Updated   time.Time `json:"updated"`
	Messages  int       `json:"messages"`
	TokensIn  int       `json:"tokens_in"`
	TokensOut int       `json:"tokens_out"`
	Cost      float64   `json:"cost"`
}
