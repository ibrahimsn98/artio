package cli

import (
	"bytes"
	"strings"
	"testing"
	"text/tabwriter"

	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestRender_JSONEmptySliceIsArray(t *testing.T) {
	out := &bytes.Buffer{}
	var empty []string
	if err := render(Deps{Out: out}, "json", empty, nil); err != nil {
		t.Fatal(err)
	}
	if out.String() != "[]\n" {
		t.Fatalf("got %q", out.String())
	}
}

func TestRender_JSONIndent(t *testing.T) {
	out := &bytes.Buffer{}
	if err := render(Deps{Out: out}, "json", map[string]int{"a": 1}, nil); err != nil {
		t.Fatal(err)
	}
	if want := "{\n  \"a\": 1\n}\n"; out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}

func TestRender_TableHeaderUppercase(t *testing.T) {
	out := &bytes.Buffer{}
	err := render(Deps{Out: out}, "table", nil, func(w *tabwriter.Writer) {
		header(w, "id", "config dir")
		row(w, "a", "")
	})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "ID") || !strings.Contains(lines[0], "CONFIG DIR") {
		t.Fatalf("got %q", out.String())
	}
	if !strings.HasSuffix(lines[1], "-") {
		t.Fatalf("empty cell should be '-': %q", lines[1])
	}
}

func TestRender_BadFormat(t *testing.T) {
	err := render(Deps{Out: &bytes.Buffer{}}, "yaml", nil, nil)
	if !errorsIs(err, domain.ErrInvalidArgument) {
		t.Fatalf("err = %v", err)
	}
}

func TestRender_JSONNoHTMLEscape(t *testing.T) {
	out := &bytes.Buffer{}
	if err := render(Deps{Out: out}, "json", []string{"claude add -- <source>"}, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "<source>") {
		t.Fatalf("got %q", out.String())
	}
}
