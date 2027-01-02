package rule

import (
	"github.com/stubbedev/shell-lsp/internal/directive"
)

type Optional uint8

const (
	NotOptional Optional = iota
	OptionalDefaultCase
	OptionalArithmeticInjection
	OptionalGlobalReassignment
	OptionalNegatedConditions
	OptionalNullaryConditions
	OptionalMaskedReturns
	OptionalRelativeSources
	OptionalSetESuppressed
	OptionalUnassignedUppercase
	OptionalDeprecateWhich
	OptionalEmptyPattern
	OptionalEtaReduction
	OptionalGoogleCommentSections
	OptionalGoogleFileHeader
	OptionalGoogleFunctionComments
	OptionalGoogleMain
	OptionalGoogleScriptLength
	OptionalGoogleShebang
	OptionalGoogleTodo
	OptionalMissingNixpkgsFollows
	OptionalNoIgnorePragmas
	OptionalPkgsLib
	OptionalQuoteSafeVariables
	OptionalRepeatedKeys
	OptionalDoubleBrackets
	OptionalDoubleEquals
	OptionalRequireHealthcheck
	OptionalLocalVariables
	OptionalTestGrouping
	OptionalVariableBraces
	OptionalStoreCopy
	OptionalTopLevelWith
	OptionalUnescapedAntiquotations
	OptionalUnusedDirectives
	OptionalUsedUnderscore
	OptionalUselessCat
	OptionalCount
)

type optionalSpec struct {
	name      string
	changes   string
	notStrict bool
}

var optionalSpecs = [OptionalCount]optionalSpec{
	OptionalDefaultCase:         {name: "add-default-case"},
	OptionalArithmeticInjection: {name: "arithmetic-injection"},
	OptionalGlobalReassignment:  {name: "avoid-global-reassignment", notStrict: true},
	OptionalNegatedConditions:   {name: "avoid-negated-conditions"},
	OptionalNullaryConditions:   {name: "avoid-nullary-conditions"},
	OptionalMaskedReturns:       {name: "check-extra-masked-returns"},
	OptionalRelativeSources:     {name: "check-relative-sources"},
	OptionalSetESuppressed:      {name: "check-set-e-suppressed"},
	OptionalUnassignedUppercase: {
		name:      "check-unassigned-uppercase",
		changes:   "SC2154 also reports unassigned variables with all-uppercase names, which are otherwise taken to come from the environment.",
		notStrict: true,
	},
	OptionalDeprecateWhich:          {name: "deprecate-which"},
	OptionalGoogleCommentSections:   {name: "google-comment-sections", notStrict: true},
	OptionalGoogleFileHeader:        {name: "google-file-header", notStrict: true},
	OptionalGoogleFunctionComments:  {name: "google-function-comments", notStrict: true},
	OptionalGoogleMain:              {name: "google-main", notStrict: true},
	OptionalGoogleScriptLength:      {name: "google-script-length", notStrict: true},
	OptionalGoogleShebang:           {name: "google-shebang", notStrict: true},
	OptionalGoogleTodo:              {name: "google-todo", notStrict: true},
	OptionalNoIgnorePragmas:         {name: "no-ignore-pragmas", notStrict: true},
	OptionalQuoteSafeVariables:      {name: "quote-safe-variables"},
	OptionalDoubleBrackets:          {name: "require-double-brackets"},
	OptionalDoubleEquals:            {name: "require-double-equals"},
	OptionalRequireHealthcheck:      {name: "require-healthcheck", notStrict: true},
	OptionalLocalVariables:          {name: "require-local-variables"},
	OptionalTestGrouping:            {name: "require-test-grouping"},
	OptionalVariableBraces:          {name: "require-variable-braces"},
	OptionalUnescapedAntiquotations: {name: "unescaped-antiquotations"},
	OptionalUnusedDirectives:        {name: "unused-directives"},
	OptionalUselessCat:              {name: "useless-use-of-cat"},
	OptionalEtaReduction:            {name: "eta-reduction"},
	OptionalEmptyPattern:            {name: "empty-pattern"},
	OptionalRepeatedKeys:            {name: "repeated-keys"},
	OptionalUsedUnderscore:          {name: "used-underscore-bindings"},
	OptionalTopLevelWith:            {name: "top-level-with"},
	OptionalStoreCopy:               {name: "store-copied-paths"},
	OptionalPkgsLib:                 {name: "pkgs-lib"},
	OptionalMissingNixpkgsFollows:   {name: "missing-nixpkgs-follows"},
}

func (c Optional) String() string { return optionalSpecs[c].name }

// changes says what the option alters in checks that run without it.
func (c Optional) Changes() string { return optionalSpecs[c].changes }

func OptionalNamed(name string) (Optional, bool) {
	for c := NotOptional + 1; c < OptionalCount; c++ {
		if optionalSpecs[c].name == name {
			return c, true
		}
	}
	return NotOptional, false
}

type OptionalSet uint64

const AllOptional OptionalSet = 1<<OptionalCount - 1

func (s OptionalSet) Has(c Optional) bool { return s&(1<<c) != 0 }

func (s *OptionalSet) Enable(name string) {
	if name == directive.All {
		*s = AllOptional
		return
	}
	if c, ok := OptionalNamed(name); ok {
		*s |= 1 << c
	}
}

func EnablesOptional(name string) bool {
	_, ok := OptionalNamed(name)
	return ok || name == directive.All
}
