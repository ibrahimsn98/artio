package shared

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
)

// CheckArg rejects a value that must not reach a tool CLI as a positional
// argument: empty (several CLIs act on everything when the target is
// missing, e.g. `marketplace update` with no name), option-like, or holding
// whitespace, control characters or invalid UTF-8.
func CheckArg(what, v string) error {
	return checkValue(what, v, false)
}

// CheckRef rejects a git ref (a branch, tag or commit) that CheckArg rejects,
// or that holds ".." or a character git forbids in ref names.
func CheckRef(ref string) error {
	if err := CheckArg("ref", ref); err != nil {
		return err
	}
	if strings.Contains(ref, "..") || strings.ContainsAny(ref, `:+*?[\^~`) {
		return fmt.Errorf(`%w: ref %q must not hold ".." or any of : + * ? [ \ ^ ~`, domain.ErrInvalidArgument, ref)
	}
	return nil
}

// MarketplaceSourceArg validates src and returns the argument a tool CLI's
// "marketplace add" takes for it (see SourceArg). Every adapter applies the
// same rules (ruling R31): src.Validate, then CheckArg, except that a local
// path may hold spaces ("Application Support", "My Plugins"): the CLI runs
// without a shell, so a space cannot split the argument. Control characters
// and invalid UTF-8 are refused in every value.
func MarketplaceSourceArg(src domain.MarketplaceSource) (string, error) {
	if err := src.Validate(); err != nil {
		return "", err
	}
	arg := SourceArg(src)
	if src.Type == domain.SourceLocal {
		if err := checkValue("local marketplace path", arg, true); err != nil {
			return "", err
		}
		return arg, nil
	}
	if err := CheckArg("marketplace source", arg); err != nil {
		return "", err
	}
	return arg, nil
}

// checkValue is CheckArg; with spaces, whitespace that is neither a control
// character nor a line or paragraph separator (a space, a no-break space)
// is allowed.
func checkValue(what, v string, spaces bool) error {
	bad := func(r rune) bool {
		return unicode.IsControl(r) ||
			(unicode.IsSpace(r) && (!spaces || unicode.In(r, unicode.Zl, unicode.Zp)))
	}
	switch {
	case v == "":
		return fmt.Errorf("%w: empty %s", domain.ErrInvalidArgument, what)
	case strings.HasPrefix(v, "-"):
		return fmt.Errorf("%w: %s %q must not start with '-'", domain.ErrInvalidArgument, what, v)
	case !utf8.ValidString(v) || strings.IndexFunc(v, bad) >= 0:
		if spaces {
			return fmt.Errorf("%w: %s %q has control characters or invalid UTF-8", domain.ErrInvalidArgument, what, v)
		}
		return fmt.Errorf("%w: %s %q has whitespace or control characters", domain.ErrInvalidArgument, what, v)
	}
	return nil
}

// Redact masks each secret in what RunCLI returned: the output and, for a
// failed command, the *domain.CommandError's stderr. secrets should be
// sorted longest first, so that a secret is masked before any shorter one
// inside it. A CLI may echo what it read from stdin or its config file;
// argv never holds a secret.
func Redact(res domain.OpResult, err error, secrets []string) (domain.OpResult, error) {
	if len(secrets) == 0 {
		return res, err
	}
	mask := func(s string) string {
		for _, v := range secrets {
			s = strings.ReplaceAll(s, v, domain.SecretMask)
		}
		return s
	}
	res.Output = mask(res.Output)
	var ce *domain.CommandError
	if errors.As(err, &ce) {
		masked := *ce
		masked.Stderr = mask(ce.Stderr)
		err = &masked
	}
	return res, err
}

// SameJSON reports whether a and b encode to the same JSON (object keys
// sorted), so a stored 120.0 equals an incoming 120.
func SameJSON(a, b any) bool {
	if reflect.DeepEqual(a, b) {
		return true
	}
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(ja, jb)
}

// FindSkill returns the first skill called name that list returns, or an
// error wrapping domain.ErrNotFound. Adapters list user skills first, so a
// user skill wins over a built-in or plugin skill of the same name.
func FindSkill(list func() ([]domain.Skill, error), name string) (domain.Skill, error) {
	skills, err := list()
	if err != nil {
		return domain.Skill{}, err
	}
	i := slices.IndexFunc(skills, func(s domain.Skill) bool { return s.Name == name })
	if i < 0 {
		return domain.Skill{}, fmt.Errorf("%w: skill %q", domain.ErrNotFound, name)
	}
	return skills[i], nil
}

// gitTimeout bounds `git rev-parse`, like the per-source update timeout.
const gitTimeout = 15 * time.Second

// GitHead runs `git -C <dir> rev-parse HEAD` through o's Runner and returns
// the commit sha.
func GitHead(ctx context.Context, o Options, dir string) (string, error) {
	res, err := o.runner().Run(ctx, execx.Cmd{Path: "git", Args: []string{"-C", dir, "rev-parse", "HEAD"}, Timeout: gitTimeout})
	if err != nil {
		return "", fmt.Errorf("git rev-parse HEAD in %s: %w", dir, err)
	}
	sha := strings.TrimSpace(res.Stdout)
	if sha == "" {
		return "", fmt.Errorf("git rev-parse HEAD in %s: no output", dir)
	}
	return sha, nil
}

// ParseTime parses an ISO timestamp; anything else gives the zero time.
func ParseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// StringList accepts a JSON or TOML array of strings ([]any after decoding,
// or []string); ok is false for anything else.
func StringList(v any) ([]string, bool) {
	switch l := v.(type) {
	case []string:
		return append([]string(nil), l...), true
	case []any:
		out := make([]string, len(l))
		for i, e := range l {
			s, ok := e.(string)
			if !ok {
				return nil, false
			}
			out[i] = s
		}
		return out, true
	}
	return nil, false
}

// Marshal encodes v like jsonedit does: without HTML escaping.
func Marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// Member is one key of an Object.
type Member struct {
	Key string
	Val any
}

// Object is a JSON object whose members are written in order.
type Object []Member

// MarshalJSON writes the members in order, without HTML escaping.
func (o Object) MarshalJSON() ([]byte, error) {
	b := []byte{'{'}
	for i, m := range o {
		k, err := Marshal(m.Key)
		if err != nil {
			return nil, err
		}
		v, err := Marshal(m.Val)
		if err != nil {
			return nil, err
		}
		if i > 0 {
			b = append(b, ',')
		}
		b = append(append(append(b, k...), ':'), v...)
	}
	return append(b, '}'), nil
}
