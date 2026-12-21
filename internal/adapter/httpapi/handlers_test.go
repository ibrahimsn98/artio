package httpapi

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestAPI_ListTools200(t *testing.T) {
	f := newFixture(t)
	var tools []apidto.Tool
	decodeJSON(t, f.do(http.MethodGet, "/api/v1/tools", ""), &tools)
	if len(tools) != 1 || tools[0].ID != apidto.ToolIDPi || !tools[0].Detected || len(tools[0].Capabilities) == 0 {
		t.Fatalf("tools = %+v", tools)
	}
}

// GET /tools shows each config directory under the server's home as ~ in
// displayDir and keeps configDir absolute.
func TestAPI_ListToolsDisplayDir(t *testing.T) {
	f := newFixture(t)
	f.adapter.Tool.ConfigDir = "/home/u/.pi/agent"
	f.cfg.Home = "/home/u"
	f.h = NewServer(f.app, f.cfg)
	f.session = login(t, f.h, loginToken)
	var tools []apidto.Tool
	decodeJSON(t, f.do(http.MethodGet, "/api/v1/tools", ""), &tools)
	if len(tools) != 1 || tools[0].ConfigDir != "/home/u/.pi/agent" || tools[0].DisplayDir != "~/.pi/agent" {
		t.Fatalf("tools = %+v", tools)
	}
}

// TestAPI_AllOperations sends every operation of the contract once and
// checks it answers 200 with JSON and reached the right port method.
func TestAPI_AllOperations(t *testing.T) {
	type log = func(*fixture) []string
	mkt := func(f *fixture) []string { return f.mkt.CallLog() }
	plg := func(f *fixture) []string { return f.plugins.CallLog() }
	skl := func(f *fixture) []string { return f.skills.CallLog() }
	mcp := func(f *fixture) []string { return f.mcp.CallLog() }
	upd := func(f *fixture) []string { return f.updates.CallLog() }
	set := func(f *fixture) []string { return f.settings.CallLog() }
	tests := []struct {
		op, method, path, body string
		log                    log
		want                   string
	}{
		{"listTools", "GET", "/api/v1/tools", "", nil, ""},
		{"listMarketplaces", "GET", "/api/v1/tools/pi/marketplaces", "", mkt, "List"},
		{"addMarketplace", "POST", "/api/v1/tools/pi/marketplaces", `{"source":{"type":"github","value":"u/r"}}`, mkt, "Add u/r"},
		{"removeMarketplace", "DELETE", "/api/v1/tools/pi/marketplaces/m1", "", mkt, "Remove m1"},
		{"updateMarketplace", "POST", "/api/v1/tools/pi/marketplaces/m1/update", "", mkt, "Update m1"},
		{"setMarketplaceSource", "PUT", "/api/v1/tools/pi/marketplaces/m1/source", `{"source":{"type":"github","value":"u/moved"}}`, mkt, "SetSource m1"},
		{"listPlugins", "GET", "/api/v1/tools/pi/plugins", "", plg, "List"},
		{"installPlugin", "POST", "/api/v1/tools/pi/plugins", `{"id":"new@m1"}`, plg, "Install new@m1"},
		{"listPluginCatalog", "GET", "/api/v1/tools/pi/plugins/catalog", "", plg, "Catalog"},
		{"uninstallPlugin", "DELETE", "/api/v1/tools/pi/plugins/p1@m1", "", plg, "Uninstall p1@m1"},
		{"enablePlugin", "POST", "/api/v1/tools/pi/plugins/p1@m1/enable", "", plg, "SetEnabled p1@m1 true"},
		{"disablePlugin", "POST", "/api/v1/tools/pi/plugins/p1@m1/disable", "", plg, "SetEnabled p1@m1 false"},
		{"updatePlugin", "POST", "/api/v1/tools/pi/plugins/p1@m1/update", "", plg, "Update p1@m1"},
		{"listSkills", "GET", "/api/v1/tools/pi/skills", "", skl, "List"},
		{"getSkill", "GET", "/api/v1/tools/pi/skills/s1", "", skl, "Get s1"},
		{"deleteSkill", "DELETE", "/api/v1/tools/pi/skills/s1", "", skl, "Delete s1"},
		{"updateSkill", "POST", "/api/v1/tools/pi/skills/s1/update", "", skl, "Update s1"},
		{"listMcpServers", "GET", "/api/v1/tools/pi/mcp-servers", "", mcp, "List"},
		{"addMcpServer", "POST", "/api/v1/tools/pi/mcp-servers", `{"name":"new","transport":"stdio","command":"npx"}`, mcp, "Add new"},
		{"getMcpServer", "GET", "/api/v1/tools/pi/mcp-servers/gh", "", mcp, "Get gh"},
		{"updateMcpServer", "PUT", "/api/v1/tools/pi/mcp-servers/gh", `{"name":"gh","transport":"stdio","command":"node"}`, mcp, "Update gh"},
		{"removeMcpServer", "DELETE", "/api/v1/tools/pi/mcp-servers/gh", "", mcp, "Remove gh"},
		{"enableMcpServer", "POST", "/api/v1/tools/pi/mcp-servers/gh/enable", "", mcp, "SetEnabled gh true"},
		{"disableMcpServer", "POST", "/api/v1/tools/pi/mcp-servers/gh/disable", "", mcp, "SetEnabled gh false"},
		{"getUpdates", "GET", "/api/v1/updates", "", nil, ""},
		{"checkUpdates", "POST", "/api/v1/updates/check", "", upd, "Check"},
		{"getSettings", "GET", "/api/v1/settings", "", set, "Load"},
		{"putSettings", "PUT", "/api/v1/settings", `{"port":8080,"updateStaleAfter":"6h","commandTimeout":"2m","tools":{}}`, set, "Save"},
	}
	if len(tests) != 28 {
		t.Fatalf("the contract has 28 operations, the table %d", len(tests))
	}
	for _, tt := range tests {
		t.Run(tt.op, func(t *testing.T) {
			f := newFixture(t)
			var v any
			decodeJSON(t, f.do(tt.method, tt.path, tt.body), &v)
			if tt.log != nil && !slices.Contains(tt.log(f), tt.want) {
				t.Fatalf("calls %q, want %q", tt.log(f), tt.want)
			}
		})
	}
}

func TestAPI_MCPListMasked(t *testing.T) {
	f := newFixture(t)
	var masked []apidto.McpServer
	decodeJSON(t, f.do(http.MethodGet, "/api/v1/tools/pi/mcp-servers", ""), &masked)
	if got := (*masked[0].Env)["TOKEN"]; got != domain.SecretMask {
		t.Fatalf("env TOKEN = %q, want mask", got)
	}
	if got := (*masked[1].Headers)["Authorization"]; got != domain.SecretMask {
		t.Fatalf("header = %q, want mask", got)
	}

	var revealed []apidto.McpServer
	decodeJSON(t, f.do(http.MethodGet, "/api/v1/tools/pi/mcp-servers?reveal=true", ""), &revealed)
	if got := (*revealed[0].Env)["TOKEN"]; got != "s3cret-value" {
		t.Fatalf("revealed env TOKEN = %q", got)
	}
}

func TestAPI_MCPGetMaskedUnlessReveal(t *testing.T) {
	f := newFixture(t)
	for target, want := range map[string]string{
		"/api/v1/tools/pi/mcp-servers/gh":              domain.SecretMask,
		"/api/v1/tools/pi/mcp-servers/gh?reveal=false": domain.SecretMask,
		"/api/v1/tools/pi/mcp-servers/gh?reveal=true":  "s3cret-value",
	} {
		var srv apidto.McpServer
		decodeJSON(t, f.do(http.MethodGet, target, ""), &srv)
		if got := (*srv.Env)["TOKEN"]; got != want {
			t.Errorf("%s: TOKEN = %q, want %q", target, got, want)
		}
	}
}

func TestAPI_RevealRejectsUnknownValues(t *testing.T) {
	f := newFixture(t)
	for _, q := range []string{"reveal=yes", "reveal=", "reveal=1", "reveal=TRUE", "reveal=true&reveal=false"} {
		for _, path := range []string{"/api/v1/tools/pi/mcp-servers", "/api/v1/tools/pi/mcp-servers/gh"} {
			rec := f.do(http.MethodGet, path+"?"+q, "")
			p := decodeProblem(t, rec, http.StatusBadRequest)
			if p.Type != "urn:artio:problem:invalid-argument" {
				t.Errorf("%s?%s: type %q", path, q, p.Type)
			}
			if strings.Contains(rec.Body.String(), "s3cret-value") {
				t.Errorf("%s?%s leaked a secret: %s", path, q, rec.Body)
			}
		}
	}
}

func TestAPI_UnknownTool400(t *testing.T) {
	f := newFixture(t)
	for _, rq := range [][2]string{
		{"GET", "/api/v1/tools/vim/plugins"},
		{"GET", "/api/v1/tools/vim/mcp-servers"},
		{"POST", "/api/v1/tools/vim/plugins/p1@m1/enable"},
		{"DELETE", "/api/v1/tools/Pi/skills/s1"},
	} {
		p := decodeProblem(t, f.do(rq[0], rq[1], ""), http.StatusBadRequest)
		if p.Type != "urn:artio:problem:invalid-argument" || !strings.Contains(p.Detail, "unknown tool") {
			t.Errorf("%s %s: %+v", rq[0], rq[1], p)
		}
	}
	if calls := f.plugins.CallLog(); len(calls) != 0 {
		t.Fatalf("plugin port called: %q", calls)
	}
}

func TestAPI_CheckUpdatesValidatesTools(t *testing.T) {
	f := newFixture(t)
	decodeProblem(t, f.do(http.MethodPost, "/api/v1/updates/check", `{"tools":["pi","vim"]}`), http.StatusBadRequest)
	if calls := f.updates.CallLog(); len(calls) != 0 {
		t.Fatalf("checked despite a bad tool: %q", calls)
	}

	var rep apidto.UpdateReport
	decodeJSON(t, f.do(http.MethodPost, "/api/v1/updates/check", `{"tools":["pi"]}`), &rep)
	if !rep.Stale || rep.CheckedAt != nil || len(rep.Items) != 1 || rep.Items[0].Ref != "p1@m1" || rep.Items[0].CheckedAt == nil {
		t.Fatalf("one tool checked, the others never: %+v", rep)
	}

	rep = apidto.UpdateReport{}
	decodeJSON(t, f.do(http.MethodPost, "/api/v1/updates/check", ""), &rep)
	if rep.Stale || rep.CheckedAt == nil {
		t.Fatalf("every tool checked: %+v", rep)
	}
}

func TestAPI_UpdatesIncludesStale(t *testing.T) {
	f := newFixture(t)
	var rep apidto.UpdateReport
	decodeJSON(t, f.do(http.MethodGet, "/api/v1/updates", ""), &rep)
	if !rep.Stale || rep.Items == nil {
		t.Fatalf("never-checked report: %+v, want stale with [] items", rep)
	}

	f.cache.Report = domain.UpdateReport{CheckedAt: testNow, Items: []domain.UpdateStatus{{Tool: domain.Pi, Ref: "x"}}}
	rep = apidto.UpdateReport{}
	decodeJSON(t, f.do(http.MethodGet, "/api/v1/updates", ""), &rep)
	if rep.Stale || len(rep.Items) != 1 {
		t.Fatalf("fresh report: %+v", rep)
	}
}

// TestAPI_EncodedSlashReachesServiceDecoded sends ids and names holding "/"
// as %2F through the real muxes: the route must match (no 404) and the
// service must see the decoded value exactly once (no double decoding).
func TestAPI_EncodedSlashReachesServiceDecoded(t *testing.T) {
	f := newFixture(t)

	decodeJSON(t, f.do(http.MethodPost, "/api/v1/tools/pi/plugins/npm:@foo%2Fpi-tools@1.0.0/enable", ""), new(apidto.OpResult))
	if calls := f.plugins.CallLog(); !slices.Contains(calls, "SetEnabled npm:@foo/pi-tools@1.0.0 true") {
		t.Fatalf("plugin calls %q", calls)
	}

	decodeJSON(t, f.do(http.MethodDelete, "/api/v1/tools/pi/marketplaces/git:github.com%2Fu%2Fr", ""), new(apidto.OpResult))
	if calls := f.mkt.CallLog(); !slices.Contains(calls, "Remove git:github.com/u/r") {
		t.Fatalf("marketplace calls %q", calls)
	}

	var srv apidto.McpServer
	decodeJSON(t, f.do(http.MethodGet, "/api/v1/tools/pi/mcp-servers/a%2Fb", ""), &srv)
	if srv.Name != "a/b" {
		t.Fatalf("name = %q, want a/b", srv.Name)
	}

	// "%252F" is a literal "%2F" in the name; decoding twice would give "/".
	srv = apidto.McpServer{}
	decodeJSON(t, f.do(http.MethodGet, "/api/v1/tools/pi/mcp-servers/x%252Fy", ""), &srv)
	if srv.Name != "x%2Fy" {
		t.Fatalf("name = %q, want x%%2Fy", srv.Name)
	}
	if calls := f.mcp.CallLog(); !slices.Contains(calls, "Get x%2Fy") {
		t.Fatalf("mcp calls %q", calls)
	}
}

func TestAPI_UpdateMCPServerName(t *testing.T) {
	f := newFixture(t)
	p := decodeProblem(t, f.do(http.MethodPut, "/api/v1/tools/pi/mcp-servers/gh",
		`{"name":"other","transport":"stdio","command":"node"}`), http.StatusBadRequest)
	if p.Type != "urn:artio:problem:invalid-argument" {
		t.Fatalf("type %q", p.Type)
	}
	if slices.ContainsFunc(f.mcp.CallLog(), func(c string) bool { return strings.HasPrefix(c, "Update") }) {
		t.Fatalf("updated despite the name mismatch: %q", f.mcp.CallLog())
	}

	// An omitted name means the server the path names; a masked secret sent
	// back unchanged keeps the stored value.
	decodeJSON(t, f.do(http.MethodPut, "/api/v1/tools/pi/mcp-servers/gh",
		`{"transport":"stdio","command":"node","env":{"TOKEN":"`+domain.SecretMask+`"}}`), new(apidto.OpResult))
	if !slices.Contains(f.mcp.CallLog(), "Update gh") {
		t.Fatalf("calls %q", f.mcp.CallLog())
	}
	if got := f.mcp.Servers[0]; got.Command != "node" || got.Env["TOKEN"] != "s3cret-value" {
		t.Fatalf("stored %+v", got)
	}
}

func TestAPI_MCPBodyValidation(t *testing.T) {
	f := newFixture(t)
	for _, body := range []string{
		`{"name":"n","transport":"carrier-pigeon","command":"x"}`,
		`{"name":"n","transport":"stdio","command":"x","scope":"galaxy"}`,
		`{"name":"n","transport":"stdio"}`,
	} {
		decodeProblem(t, f.do(http.MethodPost, "/api/v1/tools/pi/mcp-servers", body), http.StatusBadRequest)
	}
	if slices.ContainsFunc(f.mcp.CallLog(), func(c string) bool { return strings.HasPrefix(c, "Add") }) {
		t.Fatalf("added an invalid server: %q", f.mcp.CallLog())
	}
}

func TestAPI_InstallPluginEmptyID400(t *testing.T) {
	f := newFixture(t)
	decodeProblem(t, f.do(http.MethodPost, "/api/v1/tools/pi/plugins", `{"id":""}`), http.StatusBadRequest)
	if calls := f.plugins.CallLog(); len(calls) != 0 {
		t.Fatalf("calls %q", calls)
	}
}

func TestAPI_BadBody400(t *testing.T) {
	f := newFixture(t)
	for _, body := range []string{"{", "[]", `{"port":"x"}`} {
		decodeProblem(t, f.do(http.MethodPut, "/api/v1/settings", body), http.StatusBadRequest)
	}
	// A required body that is missing.
	decodeProblem(t, f.do(http.MethodPost, "/api/v1/tools/pi/plugins", ""), http.StatusBadRequest)
	if calls := f.settings.CallLog(); slices.Contains(calls, "Save") {
		t.Fatalf("saved despite a bad body: %q", calls)
	}
}

func TestAPI_PutSettingsInvalid400(t *testing.T) {
	f := newFixture(t)
	for _, body := range []string{
		`{"port":0,"updateStaleAfter":"6h","commandTimeout":"2m","tools":{}}`,
		`{"port":8080,"updateStaleAfter":"soon","commandTimeout":"2m","tools":{}}`,
		`{"port":8080,"updateStaleAfter":"6h","commandTimeout":"2m","tools":{"vim":{"configDir":"","binary":"","disabled":true}}}`,
	} {
		decodeProblem(t, f.do(http.MethodPut, "/api/v1/settings", body), http.StatusBadRequest)
	}
	var st apidto.Settings
	decodeJSON(t, f.do(http.MethodPut, "/api/v1/settings", `{"port":8080,"updateStaleAfter":"1h","commandTimeout":"5m","tools":{}}`), &st)
	if st.Port != 8080 || st.CommandTimeout != "5m" || st.Path == nil || *st.Path != "/cfg/artio/config.json" {
		t.Fatalf("settings = %+v", st)
	}
	if f.settings.Settings.Port != 8080 {
		t.Fatalf("stored port %d", f.settings.Settings.Port)
	}
}

func TestAPI_ServiceErrorsAreProblems(t *testing.T) {
	f := newFixture(t)
	f.plugins.Err = map[string]error{"Update": &domain.CommandError{
		Cmd:      []string{"pi", "update", "--token=argv-only-value", "p1@m1"},
		ExitCode: 1,
		Stderr:   "npm ERR! code E404\nnpm ERR! not in this registry",
	}}
	rec := f.do(http.MethodPost, "/api/v1/tools/pi/plugins/p1@m1/update", "")
	p := decodeProblem(t, rec, http.StatusBadGateway)
	if p.Type != "urn:artio:problem:command-failed" || !strings.Contains(p.Detail, "not in this registry") {
		t.Fatalf("problem %+v", p)
	}
	if strings.Contains(rec.Body.String(), "argv-only-value") || strings.Contains(rec.Body.String(), "pi update") {
		t.Fatalf("argv leaked: %s", rec.Body)
	}

	decodeProblem(t, f.do(http.MethodPost, "/api/v1/tools/pi/plugins", `{"id":"p1@m1"}`), http.StatusConflict)
	decodeProblem(t, f.do(http.MethodGet, "/api/v1/tools/pi/skills/nope", ""), http.StatusNotFound)
	decodeProblem(t, f.do(http.MethodGet, "/api/v1/tools/claude-code/plugins", ""), http.StatusNotFound)
}

func TestAPI_UnknownRoute404Problem(t *testing.T) {
	f := newFixture(t)
	for _, path := range []string{"/api/v1/nope", "/api/v1", "/api/v2/tools", "/api/", "/api", "/api/v1/tools/pi/plugins/p1@m1/explode"} {
		p := decodeProblem(t, f.do(http.MethodGet, path, ""), http.StatusNotFound)
		if p.Type != "urn:artio:problem:not-found" {
			t.Errorf("%s: type %q", path, p.Type)
		}
	}
}

func TestAPI_WrongMethod405Problem(t *testing.T) {
	f := newFixture(t)
	rec := f.do(http.MethodPatch, "/api/v1/tools", "")
	decodeProblem(t, rec, http.StatusMethodNotAllowed)
	if allow := rec.Header().Get("Allow"); allow != "GET, HEAD" {
		t.Fatalf("Allow %q", allow)
	}
	rec = f.do(http.MethodPost, "/api/v1/tools/pi/mcp-servers/gh", "")
	decodeProblem(t, rec, http.StatusMethodNotAllowed)
	if allow := rec.Header().Get("Allow"); allow != "GET, HEAD, PUT, DELETE" {
		t.Fatalf("Allow %q", allow)
	}
}

func TestAPI_ListsEncodeEmptyArrays(t *testing.T) {
	f := newFixture(t)
	f.plugins.CatalogEntries = nil
	rec := f.do(http.MethodGet, "/api/v1/tools/pi/plugins/catalog", "")
	var raw json.RawMessage
	decodeJSON(t, rec, &raw)
	if strings.TrimSpace(string(raw)) != "[]" {
		t.Fatalf("body %s, want []", raw)
	}
}
