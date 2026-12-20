package main

import (
	"bytes"
	"flag"
	"os"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden file")

// checksums is a release's checksums.txt, as GoReleaser writes it.
func checksums(version string) string {
	var b strings.Builder
	for i, p := range []string{"darwin_amd64", "darwin_arm64", "linux_amd64", "linux_arm64"} {
		b.WriteString(strings.Repeat(string(rune('a'+i)), 64) + "  artio_" + version + "_" + p + ".tar.gz\n")
	}
	return b.String()
}

func TestFormula_Golden(t *testing.T) {
	const golden = "testdata/artio.rb"
	got, err := formula("v1.2.3", strings.NewReader(checksums("1.2.3")))
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.WriteFile(golden, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A formula with a wrong or missing checksum fails for everyone who installs
// it, so anything unexpected stops the release step instead.
func TestFormula_Refuses(t *testing.T) {
	good := checksums("1.2.3")
	for _, tt := range []struct {
		name, tag, sums, want string
	}{
		{"a tag without v", "1.2.3", good, `"1.2.3" is not a stable version tag`},
		{"a pre-release", "v1.2.3-rc.1", checksums("1.2.3-rc.1"), "not a stable version tag"},
		{"a tag with Ruby in it", `v1.2.3"#{x}`, good, "not a stable version tag"},
		{"another version's checksums", "v1.2.4", good, "no checksum for artio_1.2.4_darwin_arm64.tar.gz"},
		{"a missing platform", "v1.2.3", strings.Replace(good, "linux_arm64", "linux_riscv64", 1), "no checksum for artio_1.2.3_linux_arm64.tar.gz"},
		{"a short checksum", "v1.2.3", strings.Replace(good, "aaaa", "", 1), "artio_1.2.3_darwin_amd64.tar.gz is not a SHA-256"},
		{"a checksum that is not hex", "v1.2.3", strings.Replace(good, "aaaa", `"#{x`, 1), "artio_1.2.3_darwin_amd64.tar.gz is not a SHA-256"},
		{"no checksums", "v1.2.3", "", "no checksum for"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			out, err := formula(tt.tag, strings.NewReader(tt.sums))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
			if out != nil {
				t.Fatalf("a formula came with the error: %s", out)
			}
		})
	}
}

// Each platform gets its own file and checksum: the order in checksums.txt
// and files artio does not package make no difference.
func TestFormula_PairsFilesWithChecksums(t *testing.T) {
	lines := strings.Split(strings.TrimSpace(checksums("1.2.3")), "\n")
	mixed := strings.Join([]string{lines[3], strings.Repeat("9", 64) + "  other.txt", lines[0], "", lines[2], lines[1]}, "\n")
	got, err := formula("v1.2.3", strings.NewReader(mixed))
	if err != nil {
		t.Fatal(err)
	}
	for platform, sum := range map[string]string{"darwin_amd64": "a", "darwin_arm64": "b", "linux_amd64": "c", "linux_arm64": "d"} {
		_, after, ok := strings.Cut(string(got), "/v1.2.3/artio_1.2.3_"+platform+".tar.gz\"\n")
		if !ok || !strings.HasPrefix(strings.TrimSpace(after), `sha256 "`+strings.Repeat(sum, 64)+`"`) {
			t.Errorf("%s does not have its own checksum:\n%s", platform, got)
		}
	}
}

func TestRun(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"v1.2.3"}, strings.NewReader(checksums("1.2.3")), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "# ") || !strings.Contains(out.String(), "class Artio < Formula") {
		t.Fatalf("out = %q", &out)
	}
	for _, args := range [][]string{nil, {"v1.2.3", "extra"}} {
		out.Reset()
		if err := run(args, strings.NewReader(checksums("1.2.3")), &out); err == nil || !strings.Contains(err.Error(), "usage") {
			t.Errorf("run(%q) = %v, want the usage", args, err)
		}
		if out.Len() > 0 {
			t.Errorf("run(%q) printed %q", args, &out)
		}
	}
}
