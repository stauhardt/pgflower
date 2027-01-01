package config

import (
	"strings"
	"testing"
)

func TestParseURIFull(t *testing.T) {
	c, err := ParseURI("postgres://alice:s3cret@db.example.com:5433/mydb")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.Host != "db.example.com" || c.Port != "5433" || c.User != "alice" || c.Pass != "s3cret" {
		t.Fatalf("unexpected conn: %+v", c)
	}
}

func TestParseURISchemePostgresql(t *testing.T) {
	c, err := ParseURI("postgresql://bob@host.internal/mydb")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.Host != "host.internal" || c.User != "bob" {
		t.Fatalf("unexpected conn: %+v", c)
	}
	if c.Port != "5432" {
		t.Fatalf("default port expected, got %q", c.Port)
	}
}

func TestParseURIDefaults(t *testing.T) {
	c, err := ParseURI("postgres://localhost")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.Host != "localhost" || c.Port != "5432" || c.User != "postgres" || c.Pass != "" {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestParseURIErrors(t *testing.T) {
	for _, uri := range []string{
		"",
		"http://example.com/db",
		"postgres://host:badport/db",
	} {
		if _, err := ParseURI(uri); err == nil {
			t.Fatalf("expected error for %q", uri)
		}
	}
}

func TestParseURIEmptyHostFallsBackToDefaults(t *testing.T) {
	c, err := ParseURI("postgres://")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.Host != "localhost" || c.Port != "5432" {
		t.Fatalf("unexpected fallback: %+v", c)
	}
}

func TestServerConnFields(t *testing.T) {
	s := Server{Name: "local", Host: "", Port: "", User: ""}
	c, err := s.Conn()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.Host != "localhost" || c.Port != "5432" || c.User != "postgres" {
		t.Fatalf("defaults not applied: %+v", c)
	}
}

func TestServerConnURIPriority(t *testing.T) {
	s := Server{Name: "x", URI: "postgres://u@h:5433/d", Host: "ignored", Port: "1"}
	c, err := s.Conn()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.Host != "h" || c.Port != "5433" || c.User != "u" {
		t.Fatalf("URI should win over fields: %+v", c)
	}
}

func TestServerLabel(t *testing.T) {
	s := Server{Name: "local", Host: "localhost", Port: "5432"}
	if got := s.Label(); got != "localhost:5432" {
		t.Fatalf("unexpected label %q", got)
	}
}

func TestThemeDefaultsFillEmpty(t *testing.T) {
	tm := Theme{Primary: "#123456"}
	got := tm.withDefaults()
	if got.Primary != "#123456" {
		t.Fatalf("configured color overwritten: %q", got.Primary)
	}
	d := DefaultTheme()
	if got.Accent != d.Accent || got.Error != d.Error || got.Cyan != d.Cyan {
		t.Fatalf("empty fields not defaulted: %+v", got)
	}
}

func TestExpandHome(t *testing.T) {
	if got := ExpandHome("~/x"); strings.HasPrefix(got, "~") {
		t.Fatalf("home not expanded: %q", got)
	}
	if got := ExpandHome("/abs/path"); got != "/abs/path" {
		t.Fatalf("absolute path changed: %q", got)
	}
}

func TestDefaultConfig(t *testing.T) {
	c := Default()
	if len(c.Servers) == 0 {
		t.Fatal("default config should have at least one server")
	}
	if c.BackupDir == "" {
		t.Fatal("default backup dir empty")
	}
	if c.Theme.Primary == "" {
		t.Fatal("default theme empty")
	}
}
