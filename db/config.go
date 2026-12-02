package db

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// TLSMode follows psql's sslmode names.
type TLSMode string

const (
	TLSDisable    TLSMode = "disable"
	TLSPrefer     TLSMode = "prefer"
	TLSRequire    TLSMode = "require"
	TLSVerifyCA   TLSMode = "verify-ca"
	TLSVerifyFull TLSMode = "verify-full"
)

// Config says where to connect. The password is deliberately not part of it,
// so it cannot end up in a log line or a saved file.
type Config struct {
	Host                          string
	Port                          uint16
	User, Database                string
	TLS                           TLSMode
	CACert, ClientCert, ClientKey string
	Timeout                       time.Duration
	ApplicationName               string
}

// NewConfig is an unencrypted connection, which suits local and Docker servers.
func NewConfig(host string, port uint16, user, database string) Config {
	return Config{Host: host, Port: port, User: user, Database: database,
		TLS: TLSDisable, Timeout: 10 * time.Second, ApplicationName: "Rowlark"}
}

// checkFiles fails early and clearly when a certificate file is missing.
func (c Config) checkFiles() error {
	for _, f := range [][2]string{{"CA certificate", c.CACert}, {"client certificate", c.ClientCert}, {"client key", c.ClientKey}} {
		if f[1] == "" {
			continue
		}
		if info, err := os.Stat(f[1]); err != nil || info.IsDir() {
			return fmt.Errorf("the %s file %s does not exist", f[0], f[1])
		}
	}
	return nil
}

// ParsePostgresURL reads a postgres:// URL and returns the password separately.
// Unknown or repeated options are errors, so a typo cannot weaken security.
func ParsePostgresURL(raw string) (Config, string, error) {
	fail := func(msg string) (Config, string, error) {
		return Config{}, "", errors.New("invalid connection settings: " + msg)
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		// Do not repeat err: it contains the URL, and so the password.
		return fail("this is not a valid URL")
	}
	if u.Scheme != "postgres" && u.Scheme != "postgresql" {
		return fail("the URL must start with postgres:// or postgresql://")
	}
	host := u.Hostname()
	if host == "" {
		return fail("the URL has no host (Unix sockets are not supported yet)")
	}
	if strings.HasPrefix(host, "/") {
		return fail("Unix sockets are not supported yet; use a host name or IP address")
	}
	user := u.User.Username()
	if user == "" {
		return fail("the URL has no user name")
	}
	password, _ := u.User.Password()
	database := strings.TrimPrefix(u.Path, "/")
	if database == "" {
		database = user
	}
	if !utf8.ValidString(user) || !utf8.ValidString(password) || !utf8.ValidString(database) {
		return fail("the URL contains text that is not valid UTF-8")
	}
	port := uint64(5432)
	if p := u.Port(); p != "" {
		if port, err = strconv.ParseUint(p, 10, 16); err != nil {
			return fail("the port is not a valid number")
		}
	}
	c := NewConfig(host, uint16(port), user, database)
	c.TLS = TLSPrefer
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return fail("the URL options cannot be read")
	}
	for key, values := range query {
		if len(values) > 1 {
			return fail(fmt.Sprintf("the URL option %q is given twice", key))
		}
		v := values[0]
		switch key {
		case "sslmode":
			switch m := TLSMode(v); m {
			case TLSDisable, TLSPrefer, TLSRequire, TLSVerifyCA, TLSVerifyFull:
				c.TLS = m
			default:
				return fail("sslmode=" + v + " is not supported")
			}
		case "sslrootcert":
			c.CACert = v
		case "sslcert":
			c.ClientCert = v
		case "sslkey":
			c.ClientKey = v
		case "application_name":
			c.ApplicationName = v
		case "connect_timeout":
			seconds, err := strconv.ParseUint(v, 10, 31)
			if err != nil {
				return fail("connect_timeout must be a whole number of seconds")
			}
			if seconds == 0 {
				return fail("connect_timeout must be at least 1 second")
			}
			c.Timeout = time.Duration(seconds) * time.Second
		default:
			return fail(fmt.Sprintf("the URL option %q is not supported", key))
		}
	}
	return c, password, nil
}
