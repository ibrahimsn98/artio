package cli

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"text/tabwriter"
)

func checkFormat(format string) error {
	if format != formatTable && format != formatJSON {
		return usageErr("unknown output format %q (use table or json)", format)
	}
	return nil
}

// render writes v as indented JSON, or calls table to fill a tabwriter. v
// must already be an apidto value: domain types have no JSON tags. A nil
// slice encodes as [] rather than null.
func render(d Deps, format string, v any, table func(*tabwriter.Writer)) error {
	if err := checkFormat(format); err != nil {
		return err
	}
	if format == formatJSON {
		if rv := reflect.ValueOf(v); rv.Kind() == reflect.Slice && rv.IsNil() {
			v = reflect.MakeSlice(rv.Type(), 0, 0).Interface()
		}
		enc := json.NewEncoder(d.Out)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false) // commands contain "<source>" placeholders
		if err := enc.Encode(v); err != nil {
			return fmt.Errorf("encode json: %w", err)
		}
		return nil
	}
	w := tabwriter.NewWriter(d.Out, 0, 8, 2, ' ', 0)
	table(w)
	return w.Flush()
}

// header writes an uppercase table header row.
func header(w *tabwriter.Writer, cols ...string) {
	_, _ = fmt.Fprintln(w, strings.ToUpper(strings.Join(cols, "\t")))
}

// row writes one table row; empty cells show as "-".
func row(w *tabwriter.Writer, cols ...string) {
	cells := make([]string, len(cols))
	for i, c := range cols {
		cells[i] = dash(c)
	}
	_, _ = fmt.Fprintln(w, strings.Join(cells, "\t"))
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
