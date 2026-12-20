// Package session хранит историю диалогов (по одному JSON-файлу на сессию).
package session

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"relay/internal/provider"
)

type Session struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
	Mode      string    `json:"mode"`
	Model     string    `json:"model"` // явный выбор модели, "" = по режиму
	Preset    string    `json:"preset"`
	Agent     bool      `json:"agent"`
	Workspace string    `json:"workspace"`
	// PrevMode is the mode to go back to when Ultra-Coding ends (it works only with the agent).
	PrevMode string `json:"prev_mode,omitempty"`
	// Team: the ids of the members of the Ultra-Coding team of this session.
	Team []string `json:"team,omitempty"`

	// Spent in this session (tokens and cost in USD), kept with it so they come back when it is opened again.
	TokensIn  int     `json:"tokens_in"`
	TokensOut int     `json:"tokens_out"`
	Cost      float64 `json:"cost"`
	LastIn    int     `json:"last_in"` // prompt size of the newest request: the context the conversation uses now
	// Messages is the whole conversation, as the user sees it in the list and when it is opened again.
	// The model does not always get all of it, see Segment.
	Messages []provider.Message `json:"messages"`

	// Context handoff. When the conversation grows too big for the model, the agent moves on to a new
	// internal session ("segment"): Messages is kept whole, but the model starts again from Handoff (a
	// saved summary; the full earlier transcript is in the scratch folder) and from Messages[SegStart:].
	// For the user nothing changes: it is still one session.
	Segment  int    `json:"segment,omitempty"`   // how many times the context was handed over
	SegStart int    `json:"seg_start,omitempty"` // the first message that the model still sees as it was
	Handoff  string `json:"handoff,omitempty"`   // the summary the current segment starts from

	// Run защищает сессию: одновременно идёт только один запрос.
	Run sync.Mutex `json:"-"`
	// AutoTools: инструменты, разрешённые на всю сессию ("always").
	AutoTools map[string]bool `json:"-"`
	// BuildOK: in this request the user agreed to an offer to build something.
	BuildOK bool `json:"-"`
	// Cancelled: in this request the user refused something or an aborting tool failed.
	Cancelled bool `json:"-"`
	// CancelReason preserves the concrete cause when an AbortOnError tool stops the request.
	CancelReason string `json:"-"`
	// UltraDelegated tracks whether the leader has handed substantive work to its selected team.
	UltraDelegated bool `json:"-"`
	// TeamMember marks an isolated UltraCode worker Agent; it gets normal agent tools but cannot delegate recursively.
	TeamMember bool `json:"-"`
	// Read: what the model has read in this request ("guide", "sdk"), see tools.NeedsRead.
	Read map[string]bool `json:"-"`
}

type Store struct {
	dir   string
	mu    sync.Mutex
	cache map[string]*Session
}

func NewStore(dir string) *Store {
	_ = os.MkdirAll(dir, 0o700)
	return &Store{dir: dir, cache: map[string]*Session{}}
}

func newID() string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	return time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(b[:])
}

// TmpDir is the scratch folder of a session: the agent keeps its own files there (notes, the saved context
// of earlier internal sessions). It lives next to the session file and goes when the session is deleted.
func (s *Store) TmpDir(id string) string {
	if id == "" || strings.ContainsAny(id, `/\.`) {
		return ""
	}
	return filepath.Join(s.dir, id+".tmp")
}

// EnsureTmp makes the scratch folder of a session if it is not there yet and returns its path.
func (s *Store) EnsureTmp(id string) (string, error) {
	d := s.TmpDir(id)
	if d == "" {
		return "", fmt.Errorf("bad session id")
	}
	return d, os.MkdirAll(d, 0o700)
}

func (s *Store) Create(mode, workspace string) *Session {
	now := time.Now()
	sess := &Session{
		ID: newID(), Title: "New session", Created: now, Updated: now,
		Mode: mode, Workspace: workspace, AutoTools: map[string]bool{},
	}
	s.mu.Lock()
	s.cache[sess.ID] = sess
	s.mu.Unlock()
	_ = s.Save(sess)
	_, _ = s.EnsureTmp(sess.ID)
	return sess
}

func (s *Store) Get(id string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess, ok := s.cache[id]; ok {
		return sess, nil
	}
	if strings.ContainsAny(id, `/\.`) {
		return nil, fmt.Errorf("bad session id")
	}
	b, err := os.ReadFile(filepath.Join(s.dir, id+".json"))
	if err != nil {
		return nil, fmt.Errorf("session %q not found", id)
	}
	var sess Session
	if err := json.Unmarshal(b, &sess); err != nil {
		return nil, err
	}
	sess.AutoTools = map[string]bool{}
	s.cache[id] = &sess
	return &sess, nil
}

func (s *Store) Save(sess *Session) error {
	sess.Updated = time.Now()
	b, err := json.MarshalIndent(sess, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.dir, sess.ID+".json"), b, 0o600)
}

type Summary struct {
	ID        string
	Title     string
	Mode      string
	Updated   time.Time
	Messages  int
	Segment   int // how many times the context was handed over to a new internal session
	TokensIn  int
	TokensOut int
	Cost      float64
}

// Delete removes a session from memory and disk. It refuses while the session is answering.
func (s *Store) Delete(id string) error {
	if strings.ContainsAny(id, `/\.`) || id == "" {
		return fmt.Errorf("bad session id")
	}
	s.mu.Lock()
	sess := s.cache[id]
	s.mu.Unlock()
	if sess != nil {
		if !sess.Run.TryLock() {
			return fmt.Errorf("the session is answering right now; stop it first")
		}
		defer sess.Run.Unlock()
	}
	s.mu.Lock()
	delete(s.cache, id)
	s.mu.Unlock()
	err := os.Remove(filepath.Join(s.dir, id+".json"))
	tmp := s.TmpDir(id)
	_, statErr := os.Stat(tmp)
	if os.IsNotExist(err) && statErr != nil {
		return fmt.Errorf("session %q not found", id)
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	// the scratch folder of the agent goes with the session
	if rerr := os.RemoveAll(tmp); rerr != nil {
		return fmt.Errorf("the session is deleted, but its scratch folder %s could not be removed: %w", tmp, rerr)
	}
	return nil
}

// List возвращает сессии с диска, новые первыми.
func (s *Store) List() []Summary {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil
	}
	var out []Summary
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".json")
		sess, err := s.Get(id)
		if err != nil {
			continue
		}
		out = append(out, Summary{ID: sess.ID, Title: sess.Title, Mode: sess.Mode, Updated: sess.Updated, Messages: len(sess.Messages), Segment: sess.Segment,
			TokensIn: sess.TokensIn, TokensOut: sess.TokensOut, Cost: sess.Cost})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out
}
