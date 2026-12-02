// Package config finds Docket's home directory and reads its settings.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/devenjarvis/docket/internal/loginenv"
	"github.com/devenjarvis/docket/internal/model"
)

// Config is ~/.docket/config.json.
type Config struct {
	// Agent is the id of a built-in agent (claude, codex, …).
	Agent string `json:"agent,omitempty"`
	// AgentCommand overrides the built-in command for that agent.
	AgentCommand string `json:"agent_command,omitempty"`
	// AgentPath lists extra directories to search for the agent.
	AgentPath []string `json:"agent_path,omitempty"`
	// PollSeconds is how often to ask GitHub for assigned PRs.
	PollSeconds int `json:"poll_seconds,omitempty"`
	// Concurrency is how many PRs an agent reads at once.
	Concurrency int `json:"concurrency,omitempty"`
	// Theme is light, dark or auto. The app keeps its own copy in the
	// webview's storage, with the colourway.
	Theme string `json:"theme,omitempty"`
	// ReceiptInReview adds the attention receipt to the posted review body.
	ReceiptInReview *bool `json:"receipt_in_review,omitempty"`
	// RunCode lets the agent execute the pull request's code in its
	// throwaway checkouts. On unless set to false.
	RunCode *bool `json:"run_code,omitempty"`
	// Tend is how the agent works on the user's own pull requests: auto
	// (on its own when the gate allows), ask (every step waits) or off.
	Tend string `json:"tend,omitempty"`
	// SelfReview is whether the agent reads the user's own pull requests the
	// way it reads others': auto (every new head), ask (when the user asks)
	// or off.
	SelfReview string `json:"self_review,omitempty"`
	// Strategy is how a pull request is read: single, panel, swarm, critic
	// or pair (see the Strategy* constants).
	Strategy string `json:"strategy,omitempty"`
	// PairLines is the pair's line limit: under the pair strategy, a change
	// with fewer changed lines (additions plus deletions) gets one reader
	// instead of two. Nil means DefaultPairLines; 0 pairs every change.
	PairLines *int `json:"pair_lines,omitempty"`
	// Instructions are the user's standing instructions, given to every
	// reading session after Docket's own prompt.
	Instructions string `json:"instructions,omitempty"`
	// Repos holds what the user set for one repository (owner/name),
	// overriding the settings above.
	Repos map[string]Repo `json:"repos,omitempty"`
	// NotifyOff lists the kinds of desktop notification the user turned
	// off (see the Notify* constants).
	NotifyOff []string `json:"notify_off,omitempty"`
	// Floors are the floor rules for every repository. The API takes and
	// shows them as "floors", a list of {axis, level, glob, why}, in POST
	// /api/settings and in the state's config; posting a list replaces it.
	Floors []model.FloorRule `json:"floors,omitempty"`
	// Prices are what each model costs, used to estimate a cost when the
	// agent reports tokens but no cost. Keyed by the model's name as the
	// agent reports it.
	Prices map[string]Price `json:"prices,omitempty"`
}

// Repo is the user's settings for one repository.
type Repo struct {
	// Off makes Docket leave the repository alone: its pull requests are not
	// read, listed or worked on.
	Off bool `json:"off,omitempty"`
	// RunCode, when set, overrides Config.RunCode here.
	RunCode *bool `json:"run_code,omitempty"`
	// Tend, when set (auto, ask or off), overrides Config.Tend here.
	Tend string `json:"tend,omitempty"`
	// SelfReview, when set (auto, ask or off), overrides Config.SelfReview.
	SelfReview string `json:"self_review,omitempty"`
	// Strategy, when set, overrides Config.Strategy here.
	Strategy string `json:"strategy,omitempty"`
	// Floors are this repository's own floor rules, on top of
	// Config.Floors. The API takes them as "floors" in POST /api/repo and
	// shows them as "floors" in each row of GET /api/repos; posting a list
	// replaces it, so an empty list clears it.
	Floors []model.FloorRule `json:"floors,omitempty"`
}

// FloorRules returns the floor rules for a repository (owner/name): the
// rules for every repository, then the repository's own.
func (c Config) FloorRules(repo string) []model.FloorRule {
	out := slices.Clone(c.Floors)
	return append(out, c.Repos[repo].Floors...)
}

// CleanFloors checks a list of floor rules as Settings posts it and returns
// it with its glob and why trimmed. The error names the first rule that is
// refused by its place in the list, from 0.
func CleanFloors(rules []model.FloorRule) ([]model.FloorRule, error) {
	out := make([]model.FloorRule, 0, len(rules))
	for i, r := range rules {
		r.Axis, r.Level = strings.TrimSpace(r.Axis), strings.TrimSpace(r.Level)
		r.Glob, r.Why = strings.TrimSpace(r.Glob), strings.TrimSpace(r.Why)
		switch {
		case !slices.Contains(model.Axes, r.Axis):
			return nil, fmt.Errorf("floors[%d]: axis must be reach, severity, reversibility or detectability", i)
		case r.Level != model.RiskMedium && r.Level != model.RiskHigh:
			return nil, fmt.Errorf("floors[%d]: level must be medium or high", i)
		case r.Glob == "":
			return nil, fmt.Errorf("floors[%d]: the glob is empty", i)
		case r.Why == "":
			return nil, fmt.Errorf("floors[%d]: say why the floor is there", i)
		}
		out = append(out, r)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// Price is a model's price in US dollars per million tokens.
type Price struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cache_read,omitempty"`
	CacheWrite float64 `json:"cache_write,omitempty"`
}

// Kinds of desktop notification the user can turn off.
const (
	NotifyRead     = "read"     // a pull request was read and waits on the user
	NotifyLane     = "lane"     // one of theirs became ready to merge, or started to need them
	NotifyActivity = "activity" // someone reviewed or commented on one of theirs
	NotifyTend     = "tend"     // the agent did steps on one of theirs, or holds one for them
)

// NotifyKinds lists every kind, in the order Settings shows them.
var NotifyKinds = []string{NotifyRead, NotifyLane, NotifyActivity, NotifyTend}

// Notifies reports whether notifications of kind are on.
func (c Config) Notifies(kind string) bool {
	for _, k := range c.NotifyOff {
		if k == kind {
			return false
		}
	}
	return true
}

// RepoOff reports whether the user turned Docket off for repo (owner/name).
func (c Config) RepoOff(repo string) bool { return c.Repos[repo].Off }

// RunsIn reports whether the agent may execute code from repo.
func (c Config) RunsIn(repo string) bool {
	if r, ok := c.Repos[repo]; ok && r.RunCode != nil {
		return *r.RunCode
	}
	return c.Runs()
}

// TendIn is the tend mode for repo: its own when set, else TendMode.
func (c Config) TendIn(repo string) string {
	switch t := c.Repos[repo].Tend; t {
	case "auto", "ask", "off":
		return t
	}
	return c.TendMode()
}

// TendMode is Tend with its default, auto.
func (c Config) TendMode() string {
	switch c.Tend {
	case "ask", "off":
		return c.Tend
	}
	return "auto"
}

// SelfIn is the self-review mode for repo: its own when set, else SelfMode.
func (c Config) SelfIn(repo string) string {
	switch t := c.Repos[repo].SelfReview; t {
	case "auto", "ask", "off":
		return t
	}
	return c.SelfMode()
}

// SelfMode is SelfReview with its default, auto.
func (c Config) SelfMode() string {
	switch c.SelfReview {
	case "ask", "off":
		return c.SelfReview
	}
	return "auto"
}

// How a pull request is read.
const (
	// StrategySingle is one session of the agent's own model, reading the
	// whole change and writing the brief.
	StrategySingle = "single"
	// StrategyPanel runs the lenses first, each a read-only session on the
	// agent's smallest model, then one session of the agent's own model
	// checks what they found and writes the brief.
	StrategyPanel = "panel"
	// StrategySwarm is the panel with the brief written on the smallest
	// model too: every session is a small one.
	StrategySwarm = "swarm"
	// StrategyCritic is one read, then a second session of the same model
	// that tries to knock down each finding and claim and rewrites the brief
	// without the ones that fall.
	StrategyCritic = "critic"
	// StrategyPair is two readers on the smallest model, one without the
	// description, then a merge on the agent's own model.
	StrategyPair = "pair"
)

// Strategies lists every strategy, in the order Settings shows them.
var Strategies = []string{StrategySingle, StrategyPanel, StrategySwarm, StrategyCritic, StrategyPair}

// DefaultPairLines is the pair's line limit when the user has not set one.
const DefaultPairLines = 100

// Pair is PairLines with its default, DefaultPairLines.
func (c Config) Pair() int {
	if c.PairLines == nil || *c.PairLines < 0 {
		return DefaultPairLines
	}
	return *c.PairLines
}

// ValidStrategy reports whether s names a strategy.
func ValidStrategy(s string) bool {
	for _, v := range Strategies {
		if s == v {
			return true
		}
	}
	return false
}

// StrategyMode is Strategy with its default, single.
func (c Config) StrategyMode() string {
	if ValidStrategy(c.Strategy) {
		return c.Strategy
	}
	return StrategySingle
}

// StrategyIn is the strategy for repo: its own when set, else StrategyMode.
func (c Config) StrategyIn(repo string) string {
	if s := c.Repos[repo].Strategy; ValidStrategy(s) {
		return s
	}
	return c.StrategyMode()
}

// MaxInstructions bounds the user's standing instructions.
const MaxInstructions = 4000

// VoiceFile is the user's writing voice, as Markdown, in Docket's home
// directory. Anything the agent drafts for the user to post under their own
// name (review comments, self-review notes to reviewers, replies on their own
// pull requests) follows it. It lives in a file, not in config.json, because a
// good voice guide is longer than a setting and is easier to edit by hand.
const VoiceFile = "voice.md"

// MaxVoice bounds how much of the voice file reaches a prompt, in characters.
const MaxVoice = 12000

// Voice is the user's writing voice from VoiceFile, or "" when there is none.
// A file longer than MaxVoice is cut at MaxVoice characters.
func Voice() string {
	v, _ := ReadVoice()
	if r := []rune(v); len(r) > MaxVoice {
		v = strings.TrimSpace(string(r[:MaxVoice]))
	}
	return v
}

// ReadVoice is the whole voice file, trimmed, for Settings to show and edit.
// A missing file is "" and no error.
func ReadVoice() (string, error) {
	h, err := Home()
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(filepath.Join(h, VoiceFile))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// WriteVoice replaces the voice file with v. An empty v removes the file, so
// drafts go back to Docket's plain default.
func WriteVoice(v string) error {
	h, err := Home()
	if err != nil {
		return err
	}
	p := filepath.Join(h, VoiceFile)
	v = strings.TrimSpace(v)
	if v == "" {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	tmp, err := os.CreateTemp(h, ".voice-*.md")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(v + "\n"); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

// MaxPollSeconds is the longest wait between checks of GitHub: one day. A
// larger saved value is read as this, which also keeps the wait inside what a
// time.Duration can hold.
const MaxPollSeconds = 24 * 60 * 60

// Poll is how often to ask GitHub, in seconds: PollSeconds, 120 when it is
// unset or under 30, and never more than MaxPollSeconds.
func (c Config) Poll() int {
	if c.PollSeconds < 30 {
		return 120
	}
	return min(c.PollSeconds, MaxPollSeconds)
}

func (c Config) Workers() int {
	if c.Concurrency < 1 {
		return 2
	}
	if c.Concurrency > 6 {
		return 6
	}
	return c.Concurrency
}

// Runs reports whether the agent may execute code from the pull request.
func (c Config) Runs() bool { return c.RunCode == nil || *c.RunCode }

func (c Config) Receipt() bool { return c.ReceiptInReview == nil || *c.ReceiptInReview }

// Home is Docket's data directory: $DOCKET_HOME, else ~/.docket.
func Home() (string, error) {
	if h := os.Getenv("DOCKET_HOME"); h != "" {
		return h, os.MkdirAll(h, 0o755)
	}
	u, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	h := filepath.Join(u, ".docket")
	return h, os.MkdirAll(h, 0o755)
}

var mu sync.Mutex

func path() (string, error) {
	h, err := Home()
	if err != nil {
		return "", err
	}
	return filepath.Join(h, "config.json"), nil
}

// lastGood is the settings as they were the last time config.json parsed.
var lastGood *Config

// Read returns the saved settings, or zero settings when none are saved.
//
// When config.json cannot be read or parsed, Read returns the error together
// with the settings as they last parsed in this process, so a file damaged
// while Docket runs does not silently turn every setting back to its default
// (run-code back on, a repository back on). If the file never parsed, the
// settings are zero.
func Read() (Config, error) {
	mu.Lock()
	defer mu.Unlock()
	return read()
}

func read() (Config, error) {
	var c Config
	p, err := path()
	if err != nil {
		return c, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		lastGood = nil
		return c, nil
	}
	if err == nil {
		if err = json.Unmarshal(b, &c); err != nil {
			err = fmt.Errorf("%s does not parse (fix it, or remove it to start from the defaults): %w", p, err)
		}
	}
	if err != nil {
		if lastGood != nil {
			return lastGood.clone(), err
		}
		return Config{}, err
	}
	good := c.clone()
	lastGood = &good
	return c, nil
}

// clone copies c deeply enough that changing the copy's maps leaves c alone.
func (c Config) clone() Config {
	if c.Repos != nil {
		c.Repos = maps.Clone(c.Repos)
	}
	if c.Prices != nil {
		c.Prices = maps.Clone(c.Prices)
	}
	c.AgentPath = slices.Clone(c.AgentPath)
	c.NotifyOff = slices.Clone(c.NotifyOff)
	return c
}

// Write saves the settings.
func Write(c Config) error {
	mu.Lock()
	defer mu.Unlock()
	return write(c)
}

func write(c Config) error {
	p, err := path()
	if err != nil {
		return err
	}
	return WriteJSON(p, c)
}

// Update reads the settings, lets change edit them and saves the result, all
// under one lock, so two saves at once cannot each write back the other's
// stale copy. It saves nothing when config.json cannot be read (writing then
// would replace the user's damaged file with near-empty settings) or when
// change returns an error.
func Update(change func(*Config) error) error {
	mu.Lock()
	defer mu.Unlock()
	c, err := read()
	if err != nil {
		return err
	}
	if err := change(&c); err != nil {
		return err
	}
	return write(c)
}

// WriteJSON writes v to path through a temporary file, so a crash never
// leaves half a file.
func WriteJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// A temporary file of this write's own: two writers of one path must not
	// share one, or the rename could publish a half-written file.
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func init() {
	loginenv.ConfiguredPath = func() []string {
		c, _ := Read()
		if c.AgentPath == nil {
			return []string{}
		}
		return c.AgentPath
	}
}
