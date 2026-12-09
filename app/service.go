// Package app is what the window can ask Go to do. It has no UI toolkit in it,
// so it is tested like any other package. Everything it returns is plain text
// and numbers: values stay exactly as the server wrote them.
//
// Load works with saved connections and real servers, as far as listing what is
// in them. New is made-up data, which also has rows, queries and edits.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"rowlark/db"
	"rowlark/model"
)

const (
	Version     = "0.1.0"
	Repository  = "https://github.com/saptarshi1996/rowlark"
	recentLimit = 5
)

// Logger drops debug and info messages. Wails logs every call from the window
// at debug level with its arguments, and Test's arguments hold a password.
func Logger(w io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelWarn}))
}

// Service holds the state behind the window. Calls from the window arrive on
// their own goroutines, so every method that touches state takes the lock.
type Service struct {
	mu      sync.Mutex
	conns   []model.Connection
	recent  []string // connection names, the last used first
	data    map[string]*held
	results map[string]*model.Table // the last run of each SQL tab
	runs    int

	// Only for saved connections; see Load.
	path     string // where they are kept, "" for sample data
	settings map[string]settings
	live     map[string]db.Driver // the open connections
	problem  error                // why the file could not be read
	fetched  map[string]*fetched  // the rows lately read, by object
	staged   map[string]*staged   // the edits not yet saved to a server, by object
	output   map[string]*output   // the rows each SQL tab last got from a server
	running  map[string]*running  // the queries not yet finished, by SQL tab
	now      func() time.Time
}

// New starts on sample data.
func New() *Service {
	conns := model.SampleConnections()
	return &Service{conns: conns, recent: recentFrom(conns), data: map[string]*held{}, results: map[string]*model.Table{}, now: time.Now,
		settings: map[string]settings{}, live: map[string]db.Driver{}, fetched: map[string]*fetched{}, staged: map[string]*staged{},
		output: map[string]*output{}, running: map[string]*running{}}
}

// Connection is a saved connection without anything secret.
type Connection struct {
	Name    string `json:"name"`
	Engine  string `json:"engine"`
	Address string `json:"address"`
	Server  string `json:"server"` // engine and, once known, version
}

type Recent struct {
	Name string `json:"name"`
	When string `json:"when"`
}

type Home struct {
	Version     string       `json:"version"`
	Repository  string       `json:"repository"`
	Connections []Connection `json:"connections"`
	Recent      []Recent     `json:"recent"`
	Problem     string       `json:"problem"` // why saved connections are missing
}

func summary(c model.Connection) Connection {
	return Connection{Name: c.Name, Engine: c.Engine, Address: c.Address, Server: c.Server()}
}

// Home is everything the home page shows.
func (s *Service) Home() Home {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := Home{Version: Version, Repository: Repository, Connections: []Connection{}, Recent: []Recent{}}
	for _, c := range s.conns {
		h.Connections = append(h.Connections, summary(c))
	}
	if s.problem != nil {
		h.Problem = s.problem.Error()
	}
	for _, name := range s.recent[:min(len(s.recent), recentLimit)] {
		if i := s.index(name); i >= 0 {
			h.Recent = append(h.Recent, Recent{Name: name, When: ago(s.conns[i].LastUsed, s.now())})
		}
	}
	return h
}

type Object struct {
	Name     string `json:"name"`
	Estimate string `json:"estimate"`
}

type Folder struct {
	Kind    string   `json:"kind"`
	Objects []Object `json:"objects"`
}

type Schema struct {
	Name    string   `json:"name"` // empty where the engine has no schemas
	Folders []Folder `json:"folders"`
}

type Database struct {
	Name    string   `json:"name"`
	Schemas []Schema `json:"schemas"`
	Loaded  bool     `json:"loaded"` // false until it has been looked into
}

// Workspace is an open connection with the tree of what is in it.
type Workspace struct {
	Connection Connection `json:"connection"`
	Databases  []Database `json:"databases"`
}

var errGone = errors.New("that connection no longer exists")

func (s *Service) index(name string) int {
	return slices.IndexFunc(s.conns, func(c model.Connection) bool { return c.Name == name })
}

func (s *Service) find(name string) (model.Connection, error) {
	i := s.index(name)
	if i < 0 {
		return model.Connection{}, errGone
	}
	return s.conns[i], nil
}

// used moves a connection to the front of the recent list. The lock must be held.
func (s *Service) used(name string) {
	s.conns[s.index(name)].LastUsed = s.now()
	s.recent = slices.DeleteFunc(s.recent, func(n string) bool { return n == name })
	s.recent = slices.Insert(s.recent, 0, name)
}

// Open connects and reads a connection's tree. ctx ends if the window stops
// waiting.
func (s *Service) Open(ctx context.Context, name string) (Workspace, error) {
	if !s.sample() {
		return s.open(ctx, name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.find(name)
	if err != nil {
		return Workspace{}, err
	}
	s.used(name)
	return Workspace{Connection: summary(c), Databases: sampleTree(c)}, nil
}

func sampleTree(c model.Connection) []Database {
	databases := []Database{}
	for _, d := range c.Databases {
		database := Database{Name: d.Name, Schemas: []Schema{}, Loaded: true}
		for _, sc := range d.Schemas {
			schema := Schema{Name: sc.Name, Folders: []Folder{}}
			for _, f := range sc.Folders {
				folder := Folder{Kind: string(f.Kind), Objects: []Object{}}
				for _, o := range f.Objects {
					folder.Objects = append(folder.Objects, Object{Name: o.Name, Estimate: o.Estimate})
				}
				schema.Folders = append(schema.Folders, folder)
			}
			database.Schemas = append(database.Schemas, schema)
		}
		databases = append(databases, database)
	}
	return databases
}

// Delete removes a connection, its password and its staged edits. The database
// is not touched.
func (s *Service) Delete(name string) error {
	s.Disconnect(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.settings[name]; ok {
		if s.problem != nil {
			return s.problem
		}
		if err := forgetPassword(c.ID); err != nil {
			return err
		}
		list := slices.DeleteFunc(s.list(), func(other settings) bool { return other.Name == name })
		if err := s.write(list); err != nil {
			return err
		}
		delete(s.settings, name)
	}
	s.rename(name, "")
	s.conns = slices.DeleteFunc(s.conns, func(c model.Connection) bool { return c.Name == name })
	return nil
}

// Disconnect closes a connection and throws away its staged edits and results.
func (s *Service) Disconnect(name string) {
	s.mu.Lock()
	for key, t := range s.data {
		if strings.HasPrefix(key, name+"\x00") {
			t.Discard()
		}
	}
	move(s.results, name, "")
	move(s.fetched, name, "")
	move(s.staged, name, "")
	move(s.output, name, "")
	s.stopRuns(name)
	d := s.live[name]
	delete(s.live, name)
	s.mu.Unlock()
	// Closing waits for anything still running, so not while holding the lock.
	if d != nil {
		_ = d.Close()
	}
}

// Unsaved counts the staged edits of one connection.
func (s *Service) Unsaved(name string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for key, t := range s.data {
		if strings.HasPrefix(key, name+"\x00") {
			n += t.Pending()
		}
	}
	for key, st := range s.staged {
		if strings.HasPrefix(key, name+"\x00") {
			n += st.count()
		}
	}
	return n
}

// rename moves everything remembered about a connection to its new name, or
// forgets it all when the new name is "".
func (s *Service) rename(old, name string) {
	if old == name {
		return
	}
	move(s.data, old, name)
	move(s.results, old, name)
	move(s.fetched, old, name)
	move(s.staged, old, name)
	move(s.output, old, name)
	s.stopRuns(old)
	if d := s.live[old]; d != nil && name != "" {
		s.live[name] = d
		delete(s.live, old)
	}
	if i := slices.Index(s.recent, old); i >= 0 {
		if name == "" {
			s.recent = slices.Delete(s.recent, i, i+1)
		} else {
			s.recent[i] = name
		}
	}
}

// move renames the entries of one connection, or drops them when name is "".
func move[V any](m map[string]V, old, name string) {
	moved := map[string]V{}
	for key, v := range m {
		rest, ok := strings.CutPrefix(key, old+"\x00")
		if !ok {
			continue
		}
		delete(m, key)
		if name != "" {
			moved[name+"\x00"+rest] = v
		}
	}
	for key, v := range moved {
		m[key] = v
	}
}

// recentFrom orders the connections that have been used, the latest first.
func recentFrom(conns []model.Connection) []string {
	used := slices.Clone(conns)
	used = slices.DeleteFunc(used, func(c model.Connection) bool { return c.LastUsed.IsZero() })
	slices.SortStableFunc(used, func(a, b model.Connection) int { return b.LastUsed.Compare(a.LastUsed) })
	names := []string{}
	for _, c := range used {
		names = append(names, c.Name)
	}
	return names
}

// ago says roughly how long before now something happened.
func ago(t, now time.Time) string {
	const day = 24 * time.Hour
	count := func(n int, unit string) string {
		if n == 1 {
			return "1 " + unit + " ago"
		}
		return fmt.Sprintf("%d %ss ago", n, unit)
	}
	switch d := now.Sub(t); {
	case d < time.Minute:
		return "Just now"
	case d < time.Hour:
		return count(int(d/time.Minute), "minute")
	case d < day:
		return count(int(d/time.Hour), "hour")
	case d < 2*day:
		return "Yesterday"
	case d < 7*day:
		return count(int(d/day), "day")
	case d < 14*day:
		return "Last week"
	case d < 60*day:
		return count(int(d/(7*day)), "week")
	}
	return t.Format("2 Jan 2006")
}
