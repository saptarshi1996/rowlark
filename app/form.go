package app

import (
	"context"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"

	"rowlark/db"
	"rowlark/model"
)

// Form is the new and edit connection dialog. TLS is one of TLSModes' names, or
// empty to follow the host.
type Form struct {
	Engine   string `json:"engine"`
	Name     string `json:"name"`
	Host     string `json:"host"`
	Port     string `json:"port"`
	User     string `json:"user"`
	Password string `json:"password"`
	Database string `json:"database"`
	TLS      string `json:"tls"`

	// Certificate paths, which only a pasted URL can set.
	CACert     string `json:"caCert"`
	ClientCert string `json:"clientCert"`
	ClientKey  string `json:"clientKey"`
}

var tlsModes = []db.TLSMode{db.TLSDisable, db.TLSPrefer, db.TLSRequire, db.TLSVerifyCA, db.TLSVerifyFull}

var tlsNames = []string{"Off", "Prefer", "Require", "Verify CA", "Verify full"}

// isLocal says whether traffic to host stays on this machine.
func isLocal(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

// tlsFor is the chosen mode, or else the safe default for the host: none on
// this machine, a verified certificate anywhere else.
func tlsFor(chosen, host string) db.TLSMode {
	if i := slices.Index(tlsNames, chosen); i >= 0 {
		return tlsModes[i]
	}
	if isLocal(strings.TrimSpace(host)) {
		return db.TLSDisable
	}
	return db.TLSVerifyFull
}

func (f Form) config() (db.Config, error) {
	port, err := strconv.ParseUint(strings.TrimSpace(f.Port), 10, 16)
	if strings.TrimSpace(f.Host) == "" || err != nil || port == 0 {
		return db.Config{}, errors.New("fill in a host and a numeric port")
	}
	c := db.NewConfig(strings.TrimSpace(f.Host), uint16(port), f.User, strings.TrimSpace(f.Database))
	c.TLS = tlsFor(f.TLS, f.Host)
	c.CACert, c.ClientCert, c.ClientKey = f.CACert, f.ClientCert, f.ClientKey
	return c, nil
}

// address is the fields as shown under a connection's name.
func (f Form) address() string {
	address := net.JoinHostPort(strings.TrimSpace(f.Host), strings.TrimSpace(f.Port))
	if f.User != "" {
		address = f.User + "@" + address
	}
	return address
}

// Form is a saved connection's settings, ready to edit. The password stays in
// the keychain, so it comes back empty.
func (s *Service) Form(name string) (Form, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.find(name)
	if err != nil {
		return Form{}, err
	}
	if !s.sample() {
		return s.settings[name].form(), nil
	}
	f := Form{Engine: c.Engine, Name: c.Name, Database: c.Databases[0].Name, TLS: c.TLS}
	address := c.Address
	if i := strings.LastIndex(address, "@"); i >= 0 {
		f.User, address = address[:i], address[i+1:]
	}
	if host, port, err := net.SplitHostPort(address); err == nil {
		f.Host, f.Port = host, port
	}
	return f, nil
}

// FromURL fills a form from a postgres:// URL.
func (s *Service) FromURL(raw string) (Form, error) {
	c, password, err := db.ParsePostgresURL(raw)
	if err != nil {
		return Form{}, err
	}
	f := Form{Engine: "PostgreSQL", Host: c.Host, Port: strconv.Itoa(int(c.Port)), User: c.User, Password: password,
		Database: c.Database, CACert: c.CACert, ClientCert: c.ClientCert, ClientKey: c.ClientKey}
	// What the URL says about TLS wins over the guess from the host.
	if i := slices.Index(tlsModes, c.TLS); i >= 0 {
		f.TLS = tlsNames[i]
	}
	return f, nil
}

// Save adds a connection (old is "") or changes the one called old, and returns
// its name.
func (s *Service) Save(old string, f Form) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name := strings.TrimSpace(f.Name)
	if name == "" {
		name = old
	}
	if name == "" {
		name = "Local " + f.Engine
	}
	if name != old && s.index(name) >= 0 {
		return "", errors.New("a connection with that name already exists")
	}
	if _, err := f.config(); err != nil {
		return "", err
	}
	if !s.sample() {
		if err := s.keep(old, name, f); err != nil {
			return "", err
		}
		return name, nil
	}
	database := strings.TrimSpace(f.Database)

	if old == "" {
		if database == "" {
			database = "default"
		}
		schema := ""
		if f.Engine == "PostgreSQL" {
			schema = "public"
		}
		s.conns = append(s.conns, model.Connection{Name: name, Engine: f.Engine, Address: f.address(), TLS: f.TLS,
			Databases: []model.Database{{Name: database, Schemas: []model.Schema{{Name: schema,
				Folders: []model.Folder{{Kind: model.Tables, Objects: []model.Object{{Name: "users", Estimate: "200"}}}}}}}}})
		return name, nil
	}

	i := s.index(old)
	if i < 0 {
		return "", errGone
	}
	c := &s.conns[i]
	c.Name, c.Address, c.TLS = name, f.address(), f.TLS
	if database != "" {
		// Cloned first: sample connections share these slices.
		c.Databases = slices.Clone(c.Databases)
		c.Databases[0].Name = database
	}
	s.rename(old, name)
	return name, nil
}

// Test tries the connection. old is the saved connection being edited, or "":
// its password is used when none is typed and the host is the same. ctx ends if
// the window stops waiting.
func (s *Service) Test(ctx context.Context, old string, f Form) error {
	c, err := f.config()
	if err != nil {
		return err
	}
	secret := f.Password
	s.mu.Lock()
	saved, ok := s.settings[old]
	s.mu.Unlock()
	if secret == "" && ok && saved.Host == c.Host {
		if secret, err = password(saved.ID); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	d, err := connect(ctx, f.Engine, c, secret)
	if err != nil {
		return err
	}
	defer d.Close()
	_, err = d.Ping(ctx)
	return err
}
