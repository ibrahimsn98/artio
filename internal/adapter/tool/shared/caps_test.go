package shared

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestSkillCaps(t *testing.T) {
	dir := filepath.Join("/home/u", ".claude", "skills")
	got := SkillCaps(dir)
	want := map[domain.Action]domain.Capability{
		domain.ActList:   {Supported: true, Via: domain.ViaFile},
		domain.ActView:   {Supported: true, Via: domain.ViaFile},
		domain.ActRemove: {Supported: true, Via: domain.ViaFile, Command: filepath.Join(dir, "<name>")},
		domain.ActUpdate: {Supported: true, Via: domain.ViaCLI, Command: "npx --yes skills@1 update -g <name>"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SkillCaps =\n%+v\nwant\n%+v", got, want)
	}
}

func TestCapabilityBuilders(t *testing.T) {
	if got := CLI("claude plugin update <id> --scope user"); got != (domain.Capability{
		Supported: true, Via: domain.ViaCLI, Command: "claude plugin update <id> --scope user",
	}) {
		t.Fatalf("CLI = %+v", got)
	}
	if got := File("/home/u/.omp/agent/mcp.json"); got != (domain.Capability{
		Supported: true, Via: domain.ViaFile, Command: "/home/u/.omp/agent/mcp.json",
	}) {
		t.Fatalf("File = %+v", got)
	}
}
