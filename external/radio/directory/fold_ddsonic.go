package directory

// ddsonic (#329, r2): the inline filter matches a station's name as the
// list shows it. sort_name folds case and accents but drops the name's
// leading punctuation ("(Meridian) Jazz" files under "meridian) jazz"), so
// a filter text that itself starts with punctuation is also matched
// against the folded name, by a function SQLite calls in the query. A text
// starting with a letter or digit cannot fall in that dropped lead, so it
// matches sort_name alone, as before. No column or table changes.

import (
	"database/sql/driver"
	"strings"
	"unicode"
	"unicode/utf8"

	"modernc.org/sqlite"

	"github.com/bjarneo/cliamp/catalog"
)

// foldNameFunc is the SQL function folding a name as the filter's text is
// folded: catalog.Fold of the trimmed name.
const foldNameFunc = "fold_shown_name"

func init() {
	// Every connection the "sqlite" driver opens after this has it.
	_ = sqlite.RegisterDeterministicScalarFunction(foldNameFunc, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		s, _ := args[0].(string)
		return catalog.Fold(strings.TrimSpace(s)), nil
	})
}

// containsWhere is the filter's condition for its folded text contains,
// with its arguments: within sort_name, or, for a text that starts with
// punctuation or a space, within the folded name of a station whose name
// starts with something other than an ASCII letter or digit (the only
// names whose sort_name can have dropped a lead; others skip the fold).
func containsWhere(contains string) (string, []any) {
	if r, _ := utf8.DecodeRuneInString(contains); unicode.IsLetter(r) || unicode.IsDigit(r) {
		return `instr(s.sort_name, ?) > 0`, []any{contains}
	}
	return `(instr(s.sort_name, ?) > 0 OR (NOT (substr(s.name, 1, 1) GLOB '[0-9A-Za-z]') AND instr(` + foldNameFunc + `(s.name), ?) > 0))`,
		[]any{contains, contains}
}
