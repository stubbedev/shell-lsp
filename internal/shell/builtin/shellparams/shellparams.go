package shellparams

import (
	"iter"
	"slices"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

var associativeByDialect = map[dialect.Dialect][]string{
	dialect.Zsh: {
		"registers", "compstate", "opt_args",
		"options", "commands", "functions", "dis_functions", "functions_source", "dis_functions_source",
		"builtins", "dis_builtins", "aliases", "dis_aliases", "galiases", "dis_galiases", "saliases",
		"dis_saliases", "parameters", "modules", "history", "jobdirs", "jobtexts", "jobstates", "nameddirs",
		"userdirs", "usergroups", "widgets", "terminfo", "termcap", "sysparams", "mapfile", "langinfo",
		"color", "colour", "fg", "fg_bold", "fg_no_bold", "bg", "bg_bold", "bg_no_bold",
		"hook_com", "backend_misc", "user_data",
	},
}

func Associative(d dialect.Dialect) iter.Seq[string] {
	return slices.Values(associativeByDialect[d])
}

func IsAssociative(d dialect.Dialect, name string) bool {
	return slices.Contains(associativeByDialect[d], name)
}
