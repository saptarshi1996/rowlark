package app

// Saved connections: the settings in a file, the passwords in the keychain.

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/zalando/go-keyring"

	"rowlark/db"
	"rowlark/model"
)

const (
	keychainService = "Rowlark"
	// Reading a large server's list of objects can take far longer than
	// connecting to it.
	openTimeout = time.Minute
)

// settings is a connection as written to the file. It has no password field on
// purpose: the password is in the keychain, filed under ID.
type settings struct {
	ID         string    `json:"id"` // stays through renames
	Name       string    `json:"name"`
	Engine     string    `json:"engine"`
	Host       string    `json:"host"`
	Port       string    `json:"port"`
	User       string    `json:"user"`
	Database   string    `json:"database"`
	TLS        string    `json:"tls"`
	CACert     string    `json:"caCert,omitempty"`
	ClientCert string    `json:"clientCert,omitempty"`
	ClientKey  string    `json:"clientKey,omitempty"`
	Version    string    `json:"version,omitempty"`
	LastUsed   time.Time `json:"lastUsed"`
}

func (c settings) form() Form {
	return Form{Engine: c.Engine, Name: c.Name, Host: c.Host, Port: c.Port, User: c.User, Database: c.Database,
		TLS: c.TLS, CACert: c.CACert, ClientCert: c.ClientCert, ClientKey: c.ClientKey}
}

func (c settings) connection() model.Connection {
	return model.Connection{Name: c.Name, Engine: c.Engine, Address: c.form().address(), TLS: c.TLS,
		Version: c.Version, LastUsed: c.LastUsed}
}

// DefaultPath is where this user's connections are kept.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Rowlark", "connections.json"), nil
}

// Load is the service on the connections saved at path.
func Load(path string) *Service {
	s := New()
	s.conns, s.recent, s.path = nil, nil, path
	var list []settings
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s // a first run
	}
	if err == nil {
		err = json.Unmarshal(b, &list)
	}
	if err != nil {
		s.problem = fmt.Errorf("could not read the saved connections in %s: %w", path, err)
		return s
	}
	for _, c := range list {
		s.conns = append(s.conns, c.connection())
		s.settings[c.Name] = c
	}
	s.recent = recentFrom(s.conns)
	return s
}

// sample says whether this is the made-up data, with no servers behind it.
func (s *Service) sample() bool { return s.path == "" }

// list is every connection as it should be written. The lock must be held.
func (s *Service) list() []settings {
	list := []settings{}
	for _, c := range s.conns {
		saved := s.settings[c.Name]
		saved.Version, saved.LastUsed = c.Version, c.LastUsed
		list = append(list, saved)
	}
	return list
}

// write replaces the file in one step, so that a crash cannot leave half of it.
// A file that could not be read is never written over.
func (s *Service) write(list []settings) error {
	if s.problem != nil {
		return s.problem
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(s.path+".new", b, 0o600); err != nil {
		return err
	}
	return os.Rename(s.path+".new", s.path)
}

// password is what the keychain holds for a connection, or "" for none.
func password(id string) (string, error) {
	p, err := keyring.Get(keychainService, id)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("could not read the password from the keychain: %w", err)
	}
	return p, nil
}

// Password is the saved password of a connection, for the dialog to show when
// the user asks to see it. It is read from the keychain only then.
func (s *Service) Password(name string) (string, error) {
	if s.sample() {
		return "", nil
	}
	s.mu.Lock()
	c, ok := s.settings[name]
	s.mu.Unlock()
	if !ok {
		return "", errGone
	}
	return password(c.ID)
}

func forgetPassword(id string) error {
	if err := keyring.Delete(keychainService, id); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return fmt.Errorf("could not remove the password from the keychain: %w", err)
	}
	return nil
}

// keep saves a new connection (old is "") or a changed one. The lock must be held.
func (s *Service) keep(old, name string, f Form) error {
	if s.problem != nil {
		return s.problem
	}
	c := settings{ID: rand.Text(), Name: name, Engine: f.Engine, Host: strings.TrimSpace(f.Host),
		Port: strings.TrimSpace(f.Port), User: f.User, Database: strings.TrimSpace(f.Database), TLS: f.TLS,
		CACert: f.CACert, ClientCert: f.ClientCert, ClientKey: f.ClientKey}
	list, i := s.list(), s.index(old)
	moved := false
	if old != "" {
		if i < 0 {
			return errGone
		}
		was := list[i]
		c.ID, c.LastUsed = was.ID, was.LastUsed
		if c.Engine == was.Engine {
			c.Version = was.Version
		}
		moved = c.Host != was.Host
	}

	// The password first: a connection is not saved without it. One saved for
	// another host is dropped, so it is never sent somewhere new unasked.
	switch {
	case f.Password != "":
		if err := keyring.Set(keychainService, c.ID, f.Password); err != nil {
			return fmt.Errorf("could not save the password in the keychain: %w", err)
		}
	case moved:
		if err := forgetPassword(c.ID); err != nil {
			return err
		}
	}

	if old == "" {
		list = append(list, c)
	} else {
		list[i] = c
	}
	if err := s.write(list); err != nil {
		if old == "" {
			_ = forgetPassword(c.ID) // nothing refers to it
		}
		return err
	}
	if old == "" {
		s.conns = append(s.conns, c.connection())
	} else {
		s.conns[i] = c.connection()
		delete(s.settings, old)
		s.rename(old, name)
	}
	s.settings[name] = c
	return nil
}

// connect opens a connection. It is a variable so tests can replace it.
var connect = func(ctx context.Context, engine string, c db.Config, password string) (db.Driver, error) {
	// The error check keeps a failed connection from becoming a non-nil Driver.
	if engine == "PostgreSQL" {
		d, err := db.ConnectPostgres(ctx, c, password)
		if err != nil {
			return nil, err
		}
		return d, nil
	}
	d, err := db.ConnectMySQL(ctx, c, password)
	if err != nil {
		return nil, err
	}
	return d, nil
}

// open connects to a saved connection and reads what is in it. Nothing is
// locked while the server is waited for.
func (s *Service) open(ctx context.Context, name string) (Workspace, error) {
	s.mu.Lock()
	c, ok := s.settings[name]
	s.mu.Unlock()
	if !ok {
		return Workspace{}, errGone
	}
	secret, err := password(c.ID)
	if err != nil {
		return Workspace{}, err
	}
	config, err := c.form().config()
	if err != nil {
		return Workspace{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, openTimeout)
	defer cancel()
	d, err := connect(ctx, c.Engine, config, secret)
	if err != nil {
		return Workspace{}, err
	}
	version, databases, err := read(ctx, d, c)
	if err != nil {
		_ = d.Close()
		return Workspace{}, err
	}

	s.mu.Lock()
	i := s.index(name)
	if i < 0 || s.settings[name].ID != c.ID {
		s.mu.Unlock()
		_ = d.Close()
		return Workspace{}, errGone
	}
	previous := s.live[name]
	s.live[name] = d
	s.conns[i].Version = version
	s.used(name)
	// Losing the time of last use is not worth failing the connection for.
	_ = s.write(s.list())
	w := Workspace{Connection: summary(s.conns[i]), Databases: databases}
	s.mu.Unlock()
	if previous != nil {
		_ = previous.Close()
	}
	return w, nil
}

var versionNumber = regexp.MustCompile(`\d+(\.\d+)+`)

// read lists the databases, and looks into the one connected to. The others are
// read when they are opened: Postgres needs a connection for each.
func read(ctx context.Context, d db.Driver, c settings) (string, []Database, error) {
	version, err := d.Ping(ctx)
	if err != nil {
		return "", nil, err
	}
	names, err := d.Databases(ctx)
	if err != nil {
		return "", nil, err
	}
	current := c.Database
	if current == "" && c.Engine == "PostgreSQL" {
		current = c.User // Postgres's own default
	}
	databases := []Database{}
	if current != "" {
		schemas, err := d.Browse(ctx, current)
		if err != nil {
			return "", nil, err
		}
		databases = append(databases, Database{Name: current, Schemas: tree(schemas), Loaded: true})
		names = slices.DeleteFunc(names, func(n string) bool { return n == current })
	}
	for _, n := range names {
		databases = append(databases, Database{Name: n, Schemas: []Schema{}})
	}
	return versionNumber.FindString(version), databases, nil
}

// Database reads what is in one database of an open connection.
func (s *Service) Database(ctx context.Context, conn, name string) (Database, error) {
	s.mu.Lock()
	d := s.live[conn]
	var made *model.Connection
	if i := s.index(conn); s.sample() && i >= 0 {
		made = &s.conns[i]
	}
	s.mu.Unlock()
	if made != nil {
		for _, database := range sampleTree(*made) {
			if database.Name == name {
				return database, nil
			}
		}
	}
	if d == nil {
		return Database{}, errors.New("not connected: reconnect and try again")
	}
	ctx, cancel := context.WithTimeout(ctx, openTimeout)
	defer cancel()
	schemas, err := d.Browse(ctx, name)
	if err != nil {
		return Database{}, err
	}
	return Database{Name: name, Schemas: tree(schemas), Loaded: true}, nil
}

// The sidebar's folders, in the order of db.ObjectKind.
var folderKinds = []model.Kind{model.Tables, model.Views, model.MaterializedViews, model.Functions,
	model.Procedures, model.Sequences, model.Types}

// tree sorts each schema's objects into folders. Empty folders are left out.
func tree(schemas []db.Schema) []Schema {
	out := []Schema{}
	for _, sc := range schemas {
		schema := Schema{Name: sc.Name, Folders: []Folder{}}
		for kind, name := range folderKinds {
			folder := Folder{Kind: string(name), Objects: []Object{}}
			for _, o := range sc.Objects {
				if int(o.Kind) == kind {
					folder.Objects = append(folder.Objects, Object{Name: o.Name, Estimate: estimate(o.Rows)})
				}
			}
			if len(folder.Objects) > 0 {
				schema.Folders = append(schema.Folders, folder)
			}
		}
		out = append(out, schema)
	}
	return out
}

// estimate shortens a row count for the sidebar.
func estimate(rows int64) string {
	switch {
	case rows < 0:
		return ""
	case rows < 1000:
		return fmt.Sprint(rows)
	case rows < 1_000_000:
		return fmt.Sprintf("%dk", rows/1000)
	}
	return fmt.Sprintf("%d.%dM", rows/1_000_000, rows%1_000_000/100_000)
}
