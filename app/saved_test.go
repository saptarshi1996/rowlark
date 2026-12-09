package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/zalando/go-keyring"

	"rowlark/db"
)

// server stands in for a database server.
type server struct {
	db.Driver
	password string
	asked    []string
	closed   bool
	fail     map[string]error
	queries  []db.TableQuery
	applied  []db.EditQuery // what Commit sent
	keyless  bool           // the tables have no primary key
	objects  []db.ObjectRef // what Structure and Definition were asked about
	mu       sync.Mutex
	in       []string
	state    db.TxState
	started  chan bool
}

func (s *server) Ping(context.Context) (string, error) {
	return "PostgreSQL 16.4 (Debian 16.4-1) on aarch64", s.fail["ping"]
}
func (s *server) Databases(context.Context) ([]string, error) {
	return []string{"analytics", "postgres", "shop"}, s.fail["databases"]
}
func (s *server) Browse(_ context.Context, name string) ([]db.Schema, error) {
	s.asked = append(s.asked, name)
	return []db.Schema{{Name: "public", Objects: []db.Object{
		{Name: "users", Kind: db.TableObject, Rows: 200}, {Name: "orders", Kind: db.TableObject, Rows: 48_123},
		{Name: "events", Kind: db.TableObject, Rows: 1_250_000}, {Name: "fresh", Kind: db.TableObject, Rows: -1},
		{Name: "active", Kind: db.ViewObject, Rows: -1}, {Name: "totals", Kind: db.FunctionObject, Rows: -1},
	}}, {Name: "empty"}}, s.fail["browse"]
}
func (s *server) Close() error { s.closed = true; return nil }

// fakeServers replaces the drivers, and returns the connections made.
func fakeServers(t *testing.T, fail map[string]error) *[]*server {
	t.Helper()
	old := connect
	t.Cleanup(func() { connect = old })
	made := &[]*server{}
	connect = func(_ context.Context, _ string, _ db.Config, password string) (db.Driver, error) {
		if err := fail["connect"]; err != nil {
			return nil, err
		}
		s := &server{started: make(chan bool), password: password, fail: fail}
		*made = append(*made, s)
		return s, nil
	}
	return made
}

func settingsFile(t *testing.T) string {
	keyring.MockInit()
	return filepath.Join(t.TempDir(), "Rowlark", "connections.json")
}

var shop = Form{Engine: "PostgreSQL", Name: "shop", Host: "db.example.com", Port: "5432", User: "app",
	Password: "zzsecret", Database: "shop", TLS: "Require", CACert: "/certs/ca.pem"}

func save(t *testing.T, s *Service, old string, f Form) {
	t.Helper()
	if _, err := s.Save(old, f); err != nil {
		t.Fatal(err)
	}
}

func TestSavedConnectionsSurviveARestart(t *testing.T) {
	path := settingsFile(t)
	made := fakeServers(t, nil)
	s := Load(path)
	if h := s.Home(); len(h.Connections) != 0 || h.Problem != "" {
		t.Fatal("a first run starts empty", h)
	}
	save(t, s, "", shop)

	// The password goes to the keychain and nowhere else.
	file, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(file), "zzsecret") {
		t.Fatal("password in the file", err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatal(info.Mode())
	}

	s = Load(path)
	h := s.Home()
	if len(h.Connections) != 1 || h.Connections[0] != (Connection{Name: "shop", Engine: "PostgreSQL", Address: "app@db.example.com:5432", Server: "PostgreSQL"}) {
		t.Fatal(h.Connections)
	}
	got, err := s.Form("shop")
	want := shop
	want.Password = ""
	if err != nil || got != want {
		t.Fatal(got, err)
	}
	if _, err := s.Open(context.Background(), "shop"); err != nil || (*made)[0].password != "zzsecret" {
		t.Fatal("not connected with the saved password", err)
	}
	// What was learnt by connecting is kept too.
	h = Load(path).Home()
	if h.Connections[0].Server != "PostgreSQL 16.4" || len(h.Recent) != 1 || h.Recent[0].When != "Just now" {
		t.Fatal(h)
	}
}

func TestOpenReadsTheServer(t *testing.T) {
	s := Load(settingsFile(t))
	made := fakeServers(t, nil)
	save(t, s, "", shop)
	w, err := s.Open(context.Background(), "shop")
	if err != nil {
		t.Fatal(err)
	}
	noNil(t, "Open", reflect.ValueOf(w))
	// The database connected to comes first and is the only one read so far.
	if len(w.Databases) != 3 || w.Databases[0].Name != "shop" || !w.Databases[0].Loaded || w.Databases[1].Loaded {
		t.Fatalf("%+v", w.Databases)
	}
	folders := w.Databases[0].Schemas[0].Folders
	if len(folders) != 3 || folders[0].Kind != "Tables" || folders[1].Kind != "Views" || folders[2].Kind != "Functions" {
		t.Fatalf("%+v", folders)
	}
	var estimates []string
	for _, o := range folders[0].Objects {
		estimates = append(estimates, o.Estimate)
	}
	if strings.Join(estimates, ",") != "200,48k,1.2M," {
		t.Fatal(estimates)
	}

	d, err := s.Database(context.Background(), "shop", "analytics")
	if err != nil || d.Name != "analytics" || !d.Loaded || len(d.Schemas) != 2 {
		t.Fatal(d, err)
	}
	noNil(t, "Database", reflect.ValueOf(d))
	if got := strings.Join((*made)[0].asked, ","); got != "shop,analytics" {
		t.Fatal(got)
	}

	// Opening again is a new connection; the old one is closed.
	if _, err := s.Open(context.Background(), "shop"); err != nil || !(*made)[0].closed || (*made)[1].closed {
		t.Fatal(err)
	}
	s.Disconnect("shop")
	if !(*made)[1].closed {
		t.Fatal("left open")
	}
	if _, err := s.Database(context.Background(), "shop", "analytics"); err == nil {
		t.Fatal("read from a closed connection")
	}
}

func TestWhichDatabaseComesFirst(t *testing.T) {
	made := fakeServers(t, nil)
	s := Load(settingsFile(t))
	f := shop
	f.Database = ""
	f.User = "postgres" // Postgres then uses the database named after the user
	save(t, s, "", f)
	w, err := s.Open(context.Background(), "shop")
	if err != nil || w.Databases[0].Name != "postgres" || !w.Databases[0].Loaded {
		t.Fatal(w, err)
	}
	// MySQL has no such default: nothing is read until a database is opened.
	f.Engine, f.Name = "MySQL", "my"
	save(t, s, "", f)
	w, err = s.Open(context.Background(), "my")
	if err != nil || w.Databases[0].Name != "analytics" || w.Databases[0].Loaded || len((*made)[1].asked) != 0 {
		t.Fatal(w, err)
	}
	// One the list leaves out is still shown when it was asked for.
	f.Database = "mysql"
	save(t, s, "my", f)
	if w, err = s.Open(context.Background(), "my"); err != nil || w.Databases[0].Name != "mysql" || len(w.Databases) != 4 {
		t.Fatal(w, err)
	}
}

func TestOpenFailures(t *testing.T) {
	boom := errors.New("boom")
	for _, step := range []string{"connect", "ping", "databases", "browse"} {
		s := Load(settingsFile(t))
		made := fakeServers(t, map[string]error{step: boom})
		save(t, s, "", shop)
		if _, err := s.Open(context.Background(), "shop"); !errors.Is(err, boom) {
			t.Error(step, err)
		}
		for _, d := range *made {
			if !d.closed {
				t.Error(step, "left a connection open")
			}
		}
	}
	s := Load(settingsFile(t))
	if _, err := s.Open(context.Background(), "nope"); err == nil {
		t.Fatal("opened nothing")
	}
}

func TestDeletedWhileConnecting(t *testing.T) {
	s := Load(settingsFile(t))
	made := fakeServers(t, nil)
	save(t, s, "", shop)
	fake := connect
	connect = func(ctx context.Context, engine string, c db.Config, password string) (db.Driver, error) {
		// Nothing may be locked while a slow server is being waited for.
		if err := s.Delete("shop"); err != nil {
			t.Fatal(err)
		}
		return fake(ctx, engine, c, password)
	}
	if _, err := s.Open(context.Background(), "shop"); err == nil || !(*made)[0].closed {
		t.Fatal("opened a deleted connection", err)
	}
}

func TestPasswordsFollowTheConnection(t *testing.T) {
	s := Load(settingsFile(t))
	made := fakeServers(t, nil)
	used := func(name string) string {
		t.Helper()
		if _, err := s.Open(context.Background(), name); err != nil {
			t.Fatal(err)
		}
		return (*made)[len(*made)-1].password
	}
	tested := func(old string, f Form) string {
		t.Helper()
		if err := s.Test(context.Background(), old, f); err != nil {
			t.Fatal(err)
		}
		return (*made)[len(*made)-1].password
	}
	save(t, s, "", shop)
	id := s.settings["shop"].ID

	f := shop
	f.Password, f.Name, f.Port = "", "renamed", "6000"
	if tested("shop", f) != "zzsecret" {
		t.Fatal("Test ignored the saved password")
	}
	save(t, s, "shop", f)
	if used("renamed") != "zzsecret" || s.settings["renamed"].ID != id || len(s.Home().Recent) != 1 {
		t.Fatal("lost by renaming")
	}

	// A saved password is never sent to a different host.
	f.Host = "other.example.com"
	if tested("renamed", f) != "" {
		t.Fatal("sent the password to another host")
	}
	save(t, s, "renamed", f)
	if used("renamed") != "" {
		t.Fatal("kept the password for another host")
	}

	f.Password = "new"
	save(t, s, "renamed", f)
	if used("renamed") != "new" {
		t.Fatal("not updated")
	}
	if err := s.Delete("renamed"); err != nil {
		t.Fatal(err)
	}
	if _, err := keyring.Get(keychainService, id); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatal("the password outlived its connection", err)
	}
	if len(Load(s.path).Home().Connections) != 0 {
		t.Fatal("still in the file")
	}
}

func TestKeychainFailures(t *testing.T) {
	s := Load(settingsFile(t))
	fakeServers(t, nil)
	save(t, s, "", shop)
	boom := errors.New("keychain locked")
	keyring.MockInitWithError(boom)
	other := shop
	other.Name = "other"
	if _, err := s.Save("", other); !errors.Is(err, boom) || len(s.Home().Connections) != 1 {
		t.Fatal("saved without its password", err)
	}
	if _, err := s.Open(context.Background(), "shop"); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	f := shop
	f.Password = ""
	if err := s.Test(context.Background(), "shop", f); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	f.Host = "other.example.com"
	if _, err := s.Save("shop", f); !errors.Is(err, boom) {
		t.Fatal("left the old password in place", err)
	}
	if err := s.Delete("shop"); !errors.Is(err, boom) || len(s.Home().Connections) != 1 {
		t.Fatal("deleted but left the password behind", err)
	}
}

func TestUnreadableSettingsAreLeftAlone(t *testing.T) {
	path := settingsFile(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := Load(path)
	if h := s.Home(); !strings.Contains(h.Problem, path) {
		t.Fatal(h.Problem)
	}
	if _, err := s.Save("", shop); err == nil {
		t.Fatal("saved over a file that could not be read")
	}
	if b, _ := os.ReadFile(path); string(b) != "{not json" {
		t.Fatal("overwritten", string(b))
	}
	// A folder where the file should be cannot be read either.
	if Load(filepath.Dir(path)).Home().Problem == "" {
		t.Fatal("no problem reported")
	}
}

func TestSettingsThatCannotBeWritten(t *testing.T) {
	path := settingsFile(t)
	fakeServers(t, nil)
	s := Load(path)
	save(t, s, "", shop)
	// A folder in the way of the temporary file stops the write.
	if err := os.Mkdir(path+".new", 0o700); err != nil {
		t.Fatal(err)
	}
	other := shop
	other.Name = "other"
	if _, err := s.Save("", other); err == nil || len(s.Home().Connections) != 1 {
		t.Fatal("claimed to save", err)
	}
	if err := s.Delete("shop"); err == nil {
		t.Fatal("claimed to delete")
	}
	blocked := Load(filepath.Join(path, "under-a-file", "connections.json"))
	if _, err := blocked.Save("", shop); err == nil {
		t.Fatal("saved under a file")
	}
}

func TestRealTablesNeverShowSampleRows(t *testing.T) {
	s := Load(settingsFile(t))
	fakeServers(t, nil)
	save(t, s, "", shop)
	r := Ref{Conn: "shop", DB: "shop", Schema: "public", Name: "users", Kind: "Tables"}
	for name, p := range map[string]Page{"rows": s.Rows(context.Background(), r, everything), "structure": s.Structure(context.Background(), r, "Columns"), "source": s.Source(context.Background(), r).Properties} {
		noNil(t, name, reflect.ValueOf(p))
		if len(p.Rows) != 0 || len(p.Columns) != 0 || p.Problem == "" {
			t.Error(name, p)
		}
	}
	if s.Source(context.Background(), r).Text != "" {
		t.Error("made-up source")
	}
	if res := s.Run(context.Background(), "shop", "shop", 1, "select * from users"); res.Ran || !res.Failed || !strings.HasPrefix(res.Status, "Not connected") {
		t.Error(res)
	}
	if _, err := s.Value(r, 0, 0); err == nil {
		t.Error("value")
	}
	if err := s.Edit(r, 0, 0, "x", false); err == nil {
		t.Error("edit")
	}
	if _, err := s.InsertSQL(r, 0); err == nil {
		t.Error("insert")
	}
	s.Discard(r)
	if res := s.Commit(context.Background(), r); res.Done != 0 || res.Failed || len(s.data) != 0 {
		t.Error("made a table up")
	}
}

func TestMySQLQueriesNameTheDatabase(t *testing.T) {
	s := Load(settingsFile(t))
	f := shop
	f.Engine, f.Name = "MariaDB", "my"
	save(t, s, "", f)
	// The connection may be using another database than the table's.
	r := Ref{Conn: "my", DB: "archive", Name: "users", Kind: "Tables"}
	if got := s.SelectSQL(r); got != "SELECT * FROM archive.users LIMIT 100;" {
		t.Fatal(got)
	}
}

func TestDefaultPath(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	p, err := DefaultPath()
	if err != nil || !strings.HasSuffix(p, filepath.Join("Rowlark", "connections.json")) {
		t.Fatal(p, err)
	}
	t.Setenv("HOME", "")
	if _, err := DefaultPath(); err == nil {
		t.Fatal("no home")
	}
}

// The whole way through, against the real servers from docker-compose.yml.
func TestOpenRealServers(t *testing.T) {
	if os.Getenv("ROWLARK_DB_TESTS") == "" {
		t.Skip("set ROWLARK_DB_TESTS=1")
	}
	s := Load(settingsFile(t))
	for engine, port := range map[string]string{"PostgreSQL": "54316", "MySQL": "33080", "MariaDB": "33106"} {
		f := Form{Engine: engine, Name: engine, Host: "127.0.0.1", Port: port, User: "rowlark", Password: "rowlark", Database: "rowlark_test"}
		save(t, s, "", f)
		w, err := s.Open(context.Background(), engine)
		if err != nil || w.Databases[0].Name != "rowlark_test" || !w.Databases[0].Loaded || !strings.ContainsAny(w.Connection.Server, "0123456789") {
			t.Fatal(engine, w, err)
		}
		if _, err := s.Database(context.Background(), engine, "rowlark_test"); err != nil {
			t.Fatal(engine, err)
		}
		s.Disconnect(engine)
		f.Password, f.Name = "wrong", engine+" wrong"
		save(t, s, "", f)
		if _, err := s.Open(context.Background(), f.Name); err == nil || strings.Contains(err.Error(), "wrong password:") {
			t.Fatal(engine, err)
		}
	}
}

func TestShowingASavedPassword(t *testing.T) {
	s := Load(settingsFile(t))
	save(t, s, "", shop)
	if p, err := s.Password("shop"); err != nil || p != "zzsecret" {
		t.Fatal(err)
	}
	f := shop
	f.Password, f.Name = "", "bare"
	save(t, s, "", f)
	if p, err := s.Password("bare"); err != nil || p != "" {
		t.Fatal("a password out of nowhere", err)
	}
	if _, err := s.Password("nope"); err == nil {
		t.Fatal("no such connection")
	}
	keyring.MockInitWithError(errors.New("locked"))
	if _, err := s.Password("shop"); err == nil {
		t.Fatal("a locked keychain")
	}
	// Sample connections have no passwords.
	if p, err := New().Password("local-postgres"); err != nil || p != "" {
		t.Fatal(p, err)
	}
}
