// The module in Nina's own module host (nina-live wasmplug), on invented pages.
package moduletest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-kitchen-plugin/plugin"
	"github.com/nina-ai-dev/nina-live/wasmplug"
)

var wasm []byte

// TestMain builds the module with plain Go for wasip1 (NINA_TEST_WASM: a module built already, as CI's TinyGo one).
func TestMain(m *testing.M) {
	if f := os.Getenv("NINA_TEST_WASM"); f != "" {
		var err error
		if wasm, err = os.ReadFile(f); err != nil {
			panic(err)
		}
		os.Exit(m.Run())
	}
	dir, err := os.MkdirTemp("", "npp-wasm")
	if err != nil {
		panic(err)
	}
	out := filepath.Join(dir, "nina-kitchen.wasm")
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", out, "../cmd/nina-kitchen")
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0")
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		panic("building the module: " + err.Error())
	}
	if wasm, err = os.ReadFile(out); err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// oldSettings: a card filled in before 0.6.0, with Mealie's and Grocy's addresses and tokens: read as nothing now.
const (
	oldToken    = "mealie-secret-token-123"
	oldSettings = `{"mealie_url": "http://mealie.test/", "mealie_token": "` + oldToken + `", "grocy_url": "http://grocy.test", "grocy_key": "grocy-secret-key-456"}`
)

// service: invented answers from testdata (pages), by method and what the URL contains (the first that matches);
// every request kept with its credential header and its body.
type service struct {
	routes [][3]string // method, part of the URL, file ("" : {})
	code   int
	reqs   []string
	auth   []string
	bodies []string
}

func (s *service) RoundTrip(r *http.Request) (*http.Response, error) {
	u := r.URL.String()
	s.reqs = append(s.reqs, r.Method+" "+u)
	s.auth = append(s.auth, r.Header.Get("Authorization")+r.Header.Get("GROCY-API-KEY"))
	var b []byte
	if r.Body != nil {
		b, _ = io.ReadAll(r.Body)
	}
	s.bodies = append(s.bodies, string(b))
	for _, rt := range s.routes {
		if r.Method == rt[0] && strings.Contains(u, rt[1]) {
			body := []byte("{}")
			if rt[2] != "" {
				var err error
				if body, err = os.ReadFile(filepath.Join("..", "plugin", "testdata", rt[2])); err != nil {
					return nil, err
				}
			}
			code := 200
			if s.code != 0 {
				code = s.code
			}
			return &http.Response{StatusCode: code, Body: io.NopCloser(bytes.NewReader(body)), Header: http.Header{}, Request: r}, nil
		}
	}
	return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("no such thing")), Header: http.Header{}, Request: r}, nil
}

func load(t *testing.T, out http.RoundTripper, cfg string) (*wasmplug.Plugin, *bytes.Buffer) {
	t.Helper()
	data := t.TempDir()
	if cfg != "" {
		os.WriteFile(filepath.Join(data, "config"), []byte(cfg), 0o600)
	}
	var log bytes.Buffer
	p, err := wasmplug.Load(context.Background(), wasm, wasmplug.Config{Name: "kitchen", Data: data, Out: out, Log: &log, Tick: -1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close(context.Background()) })
	return p, &log
}

func call(t *testing.T, p *wasmplug.Plugin, tool, args string) map[string]any {
	t.Helper()
	b, err := p.Tool(context.Background(), []byte(tool), []byte(args))
	if err != nil {
		t.Fatalf("%s %s: %v", tool, args, err)
	}
	var a map[string]any
	if err := json.Unmarshal(b, &a); err != nil {
		t.Fatalf("%s: not JSON: %v: %s", tool, err, b)
	}
	if s, _ := a["source"].(string); tool != "kitchen_lists" && tool != "kitchen_page" && !strings.Contains(s, "the person's own") {
		t.Errorf("%s: its source not named: %q", tool, s)
	}
	return a
}

func js(v any) string { b, _ := json.Marshal(v); return string(b) }

// Since 0.6.0 there is nothing to set up (the user, 2026-12-20: Mealie and Grocy deprecated): its lists, what is in
// and its recipes are her own store's, and nothing is asked of any service. CONTROLS: a card filled in before (their
// addresses and tokens) changes none of it, asks nothing and logs no token; the Mealie-only tools are no tools now.
func TestNothingToSetUp(t *testing.T) {
	s := &service{}
	for _, cfg := range []string{"", oldSettings} {
		p, log := load(t, s, cfg)
		for _, tool := range []string{"kitchen_lists", "kitchen_stock", "kitchen_recipes"} {
			if b, err := p.Tool(context.Background(), []byte(tool), []byte(`{}`)); err != nil || !strings.Contains(string(b), "kept by Nina (no server)") {
				t.Errorf("%q: %s, her own: %s %v", cfg, tool, b, err)
			}
		}
		if a := call(t, p, "kitchen_lists", `{}`); js(a["lists"]) != `[{"id":"own:shopping","name":"Shopping list","source":"the person's own kitchen, kept by Nina (no server)"}]` {
			t.Errorf("%q: its own list only: %s", cfg, js(a))
		}
		for _, tool := range []string{"kitchen_week", "kitchen_plan"} {
			if _, err := p.Tool(context.Background(), []byte(tool), []byte(`{}`)); err == nil || !strings.Contains(err.Error(), "no tool") {
				t.Errorf("%q: %s: %v", cfg, tool, err)
			}
		}
		if strings.Contains(log.String(), oldToken) {
			t.Errorf("a token in her log: %s", log)
		}
	}
	if len(s.reqs) != 0 {
		t.Fatalf("asked: %v", s.reqs)
	}
}

// Its version is plugin.yaml's.
func TestItsVersion(t *testing.T) {
	b, err := os.ReadFile("../plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "\nversion: "+plugin.Version+"\n") {
		t.Fatalf("plugin.yaml's version is not %s", plugin.Version)
	}
}
