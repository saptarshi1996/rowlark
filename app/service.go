// Package app is what the window can ask Go to do. It has no UI toolkit in it,
// so it is tested like any other package. Everything it returns is plain text
// and numbers: values stay exactly as the server wrote them.
//
// The app still runs on sample data. Only Test reaches a real server.
package app

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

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
	now     func() time.Time
}

// New starts on sample data.
func New() *Service {
	conns := model.SampleConnections()
	return &Service{conns: conns, recent: recentFrom(conns), data: map[string]*held{}, results: map[string]*model.Table{}, now: time.Now}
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

// Open reads a connection's tree and moves it to the front of the recent list.
func (s *Service) Open(name string) (Workspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.find(name)
	if err != nil {
		return Workspace{}, err
	}
	s.conns[s.index(name)].LastUsed = s.now()
	s.recent = slices.DeleteFunc(s.recent, func(n string) bool { return n == name })
	s.recent = slices.Insert(s.recent, 0, name)

	w := Workspace{Connection: summary(c), Databases: []Database{}}
	for _, d := range c.Databases {
		database := Database{Name: d.Name, Schemas: []Schema{}}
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
		w.Databases = append(w.Databases, database)
	}
	return w, nil
}

// Delete removes a connection from the list and forgets its staged edits. The
// database is not touched.
func (s *Service) Delete(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rename(name, "")
	s.conns = slices.DeleteFunc(s.conns, func(c model.Connection) bool { return c.Name == name })
}

// Disconnect throws away the staged edits and results of a connection.
func (s *Service) Disconnect(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, t := range s.data {
		if strings.HasPrefix(key, name+"\x00") {
			t.Discard()
		}
	}
	move(s.results, name, "")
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
