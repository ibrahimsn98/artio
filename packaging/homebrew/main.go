// Command homebrew prints the Homebrew formula for a release of artio. It
// takes the release's tag as its argument and checksums.txt on stdin:
//
//	go run ./packaging/homebrew v1.2.3 < checksums.txt > artio.rb
//
// The homebrew workflow runs it when a release is published and puts the
// result in the tap, github.com/ibrahimsn98/homebrew-tap.
package main

import (
	"bufio"
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"text/template"
)

const downloads = "https://github.com/ibrahimsn98/artio/releases/download/"

var (
	//go:embed artio.rb.tmpl
	source string
	tmpl   = template.Must(template.New("artio.rb").Parse(source))

	stableTag = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)
	sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "homebrew:", err)
		os.Exit(1)
	}
}

func run(args []string, checksums io.Reader, out io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: homebrew <tag> < checksums.txt")
	}
	rb, err := formula(args[0], checksums)
	if err != nil {
		return err
	}
	_, err = out.Write(rb)
	return err
}

// release is what the template fills the formula in from.
type release struct {
	tag  string
	sums map[string]string // file name to checksum
}

type file struct{ URL, SHA256 string }

// File returns the archive for platform, named as in .goreleaser.yaml.
func (r release) File(platform string) (file, error) {
	name := fmt.Sprintf("artio_%s_%s.tar.gz", strings.TrimPrefix(r.tag, "v"), platform)
	sum, ok := r.sums[name]
	if !ok {
		return file{}, fmt.Errorf("no checksum for %s", name)
	}
	if !sha256Hex.MatchString(sum) {
		return file{}, fmt.Errorf("the checksum for %s is not a SHA-256: %q", name, sum)
	}
	return file{URL: downloads + r.tag + "/" + name, SHA256: sum}, nil
}

// formula returns the formula for the release tagged tag, whose checksums.txt
// is checksums. It refuses pre-releases, which the tap does not carry.
func formula(tag string, checksums io.Reader) ([]byte, error) {
	if !stableTag.MatchString(tag) {
		return nil, fmt.Errorf("%q is not a stable version tag such as v1.2.3", tag)
	}
	r := release{tag: tag, sums: map[string]string{}}
	lines := bufio.NewScanner(checksums)
	for lines.Scan() {
		if sum, name, ok := strings.Cut(lines.Text(), "  "); ok {
			r.sums[name] = sum
		}
	}
	if err := lines.Err(); err != nil {
		return nil, fmt.Errorf("read the checksums: %w", err)
	}
	var b bytes.Buffer
	if err := tmpl.Execute(&b, r); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
