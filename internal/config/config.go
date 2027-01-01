// Package config loads and persists pgflower settings.
//
// Settings live in ~/.pgflower.json (JSON, mode 0600): the list of known
// PostgreSQL servers, the backup directory, and the UI theme (one color per
// role). A missing file yields the built-in defaults; a corrupt file is
// moved aside instead of being silently overwritten.
package config

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Conn is a PostgreSQL connection target.
type Conn struct {
	Host string
	Port string
	User string
	Pass string
}

// Server is one named entry in the server tree. A server is defined either
// by a libpq URI (postgres://user:pass@host:port/db) or by individual
// fields. When SSHAlias is set, the connection goes through an SSH tunnel
// opened with that ~/.ssh/config alias (which must carry its own
// LocalForward); Host/Port then describe the tunnel's local end.
type Server struct {
	Name     string `json:"name"`
	URI      string `json:"uri,omitempty"`
	Host     string `json:"host,omitempty"`
	Port     string `json:"port,omitempty"`
	User     string `json:"user,omitempty"`
	Pass     string `json:"password,omitempty"`
	SSHAlias string `json:"ssh_alias,omitempty"`
}

// Conn resolves the effective connection parameters for the server,
// applying the usual defaults (localhost, 5432, postgres) to empty fields.
func (s Server) Conn() (Conn, error) {
	if s.URI != "" {
		return ParseURI(s.URI)
	}
	c := Conn{Host: s.Host, Port: s.Port, User: s.User, Pass: s.Pass}
	c.SetDefaults()
	return c, nil
}

// SetDefaults fills empty connection fields with the usual defaults.
func (c *Conn) SetDefaults() {
	if c.Host == "" {
		c.Host = "localhost"
	}
	if c.Port == "" {
		c.Port = "5432"
	}
	if c.User == "" {
		c.User = "postgres"
	}
}

// Label returns a short human-readable description of the server target
// (host:port), used in the tree and pickers.
func (s Server) Label() string {
	c, err := s.Conn()
	if err != nil {
		return s.Name
	}
	return c.Host + ":" + c.Port
}

// ParseURI parses a libpq connection URI of the form
// postgres://user:password@host:port/dbname (the postgresql:// scheme is
// also accepted). Missing parts fall back to the usual defaults. Any query
// parameters and the database path are parsed but not used by pgflower,
// which always names the database explicitly.
func ParseURI(uri string) (Conn, error) {
	var c Conn
	uri = strings.TrimSpace(uri)
	if uri == "" {
		return c, fmt.Errorf("empty connection URI")
	}
	u, err := url.Parse(uri)
	if err != nil {
		return c, fmt.Errorf("invalid connection URI: %v", err)
	}
	if u.Scheme != "postgres" && u.Scheme != "postgresql" {
		return c, fmt.Errorf("invalid URI scheme %q (expected postgres:// or postgresql://)", u.Scheme)
	}
	if h := u.Hostname(); h != "" {
		c.Host = h
	}
	if p := u.Port(); p != "" {
		c.Port = p
	}
	if u.User != nil {
		c.User = u.User.Username()
		if pw, ok := u.User.Password(); ok {
			c.Pass = pw
		}
	}
	c.SetDefaults()
	return c, nil
}

// Theme holds the UI colors, one per role. Fields left empty in the config
// file fall back to the built-in defaults when the theme is applied.
//
// Font family and font size are intentionally NOT part of the theme: a
// terminal UI cannot change its own font — that is a setting of the
// terminal emulator (Windows Terminal, iTerm2, GNOME Terminal, ...).
type Theme struct {
	Primary string `json:"primary"` // selection highlight, brand
	Accent  string `json:"accent"`  // OK status, panel titles
	Warning string `json:"warning"` // caution
	Error   string `json:"error"`   // errors, destructive actions
	Subtle  string `json:"subtle"`  // labels, hints, dimmed text
	Text    string `json:"text"`    // normal foreground
	Panel   string `json:"panel"`   // header/footer bar background
	Border  string `json:"border"`  // panel borders
	Cyan    string `json:"cyan"`    // sizes, values, section titles
}

// DefaultTheme returns the built-in palette (Catppuccin Mocha + Charm
// purple, inherited from the upstream project).
func DefaultTheme() Theme {
	return Theme{
		Primary: "#7D56F4",
		Accent:  "#04B575",
		Warning: "#F9E2AF",
		Error:   "#F38BA8",
		Subtle:  "#6C7086",
		Text:    "#CDD6F4",
		Panel:   "#181825",
		Border:  "#313244",
		Cyan:    "#89DCEB",
	}
}

// withDefaults returns the theme with any empty field replaced by the
// built-in default for that role.
func (t Theme) withDefaults() Theme {
	d := DefaultTheme()
	for _, f := range []struct {
		v *string
		d string
	}{
		{&t.Primary, d.Primary},
		{&t.Accent, d.Accent},
		{&t.Warning, d.Warning},
		{&t.Error, d.Error},
		{&t.Subtle, d.Subtle},
		{&t.Text, d.Text},
		{&t.Panel, d.Panel},
		{&t.Border, d.Border},
		{&t.Cyan, d.Cyan},
	} {
		if *f.v == "" {
			*f.v = f.d
		}
	}
	return t
}

// Config is the full pgflower configuration.
type Config struct {
	Servers   []Server `json:"servers"`
	BackupDir string   `json:"backup_dir"`
	Theme     Theme    `json:"theme"`
}

// Path returns the config file location (~/.pgflower.json).
func Path() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".pgflower.json")
}

// LogDir is where per-operation logs are written.
func (c *Config) LogDir() string {
	return filepath.Join(c.BackupDir, "logs")
}

// Default returns the built-in defaults: one local server, a backup
// directory under the home directory, and the default theme.
func Default() *Config {
	home, _ := os.UserHomeDir()
	return &Config{
		Servers: []Server{
			{Name: "local", Host: "localhost", Port: "5432", User: "postgres"},
		},
		BackupDir: filepath.Join(home, "pgflower-backups"),
		Theme:     DefaultTheme(),
	}
}

// Load reads ~/.pgflower.json layered over the defaults. A missing file
// just yields the defaults. A corrupt file is moved aside (kept for
// recovery) and defaults are used, so a bad edit never destroys the
// previous configuration.
func Load() *Config {
	c := Default()
	data, err := os.ReadFile(Path())
	if err != nil {
		return c
	}
	if uerr := json.Unmarshal(data, c); uerr != nil {
		_ = os.Rename(Path(), Path()+".corrupt."+time.Now().Format("20060102_150405"))
		fmt.Fprintln(os.Stderr, "pgflower: config file was corrupt; moved it aside to a .corrupt.* file and started from defaults:", uerr)
		return Default()
	}
	c.BackupDir = ExpandHome(c.BackupDir)
	if len(c.Servers) == 0 {
		c.Servers = Default().Servers
	}
	c.Theme = c.Theme.withDefaults()
	return c
}

// Save writes the config atomically (tmp file + rename) with mode 0600.
// Atomicity matters because a crash mid-write would otherwise corrupt the
// whole configuration; the mode matters because the file contains database
// passwords.
func (c *Config) Save() error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := Path() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, Path()); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Chmod(Path(), 0o600)
	return nil
}

// AddServer appends a server, or replaces the existing entry with the same
// name, and persists the config.
func (c *Config) AddServer(s Server) error {
	for i, e := range c.Servers {
		if e.Name == s.Name {
			c.Servers[i] = s
			return c.Save()
		}
	}
	c.Servers = append(c.Servers, s)
	return c.Save()
}

// ExpandHome expands ${HOME}, $HOME and a leading ~ (or ~\ on Windows) in a
// path.
func ExpandHome(p string) string {
	home, _ := os.UserHomeDir()
	p = strings.ReplaceAll(p, "${HOME}", home)
	p = strings.ReplaceAll(p, "$HOME", home)
	switch {
	case p == "~":
		p = home
	case strings.HasPrefix(p, "~/"):
		p = filepath.Join(home, p[2:])
	case strings.HasPrefix(p, `~\`):
		p = filepath.Join(home, p[2:])
	}
	return p
}
