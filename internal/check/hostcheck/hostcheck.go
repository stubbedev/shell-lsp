package hostcheck

import (
	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

const (
	CodeJustSyntax finding.Code = finding.JustBase + 1 + iota
	CodeJustUnknownRecipe
	CodeJustUnknownVariable
	CodeJustUnknownFunction
	CodeJustFunctionArguments
	CodeJustDependencyArguments
	CodeJustUnknownSetting
	CodeJustUnknownAttribute
	CodeJustDuplicateRecipe
	CodeJustDuplicateVariable
	CodeJustDuplicateAlias
	CodeJustCircular
	CodeJustUnusedParameter
	CodeJustUnusedVariable
	CodeJustDuplicateSetting
	CodeJustSettingValue
	CodeJustUnknownModule
	CodeJustMissingFile
	CodeJustParameterOrder
	CodeJustAttributeArguments
	CodeJustIndentation
	CodeJustDeprecated
	CodeJustNeedsSetting
	CodeJustAbsentModule
	CodeJustDuplicateFunction
	CodeJustConstContext
)

const (
	CodeMakeSyntax finding.Code = finding.MakeBase + 1 + iota
	CodeMakeConditional
	CodeMakeDefine
	CodeMakeRecipePrefix
	CodeMakeRecipeOutsideRule
	CodeMakeUndefinedVariable
	CodeMakeRecursiveVariable
	CodeMakePhonyWithoutRule
	CodeMakeDuplicateRecipe
	CodeMakeUnknownFunction
	CodeMakeFunctionArguments
	CodeMakeUnterminatedReference
	CodeMakeMissingInclude
	CodeMakeUnusedVariable
	CodeMakeDeferredUnterminatedReference
	CodeMakePatternMismatch
	CodeMakeNotPhony
)

const (
	CodeDockerSyntax finding.Code = finding.DockerBase + 1 + iota
	CodeDockerUnknownInstruction
	CodeDockerUnknownFlag
	CodeDockerJSONArgsRecommended
	CodeDockerUnknownStage
	CodeDockerUndefinedVariable
	CodeDockerDuplicateStage
	CodeDockerUnusedArg
	CodeDockerStageNameCasing
	CodeDockerFromAsCasing
	CodeDockerEmptyContinuation
	CodeDockerInstructionCasing
	CodeDockerReservedStageName
	CodeDockerMaintainerDeprecated
	CodeDockerWorkdirRelative
	CodeDockerMultipleInstructions
	CodeDockerLegacyKeyValue
	CodeDockerSecretInArgOrEnv
	CodeDockerExposeProtoCasing
	CodeDockerExposeInvalidFormat
	CodeDockerInvalidDefaultArgInFrom
	CodeDockerConstantPlatform
	CodeDockerRedundantTargetPlatform
	CodeDockerStageUsedBeforeDefinition
)

const (
	CodeNixSyntax finding.Code = finding.NixBase + 1 + iota
	CodeNixUndefinedVariable
	CodeNixDuplicateAttribute
	CodeNixDuplicateFormal
	CodeNixUnusedLet
	CodeNixUnusedArgument
	CodeNixUnusedFormal
	CodeNixUselessParens
	CodeNixRedundantIf
	CodeNixRedundantRec
	CodeNixSpelledInherit
	CodeNixOrIdentifier
	CodeNixEmptyBinding
	CodeNixUnescapedAntiquotation
	CodeNixBoolComparison
	CodeNixManualInheritFrom
	CodeNixLegacyLet
	CodeNixCollapsibleLet
	CodeNixEtaReduction
	CodeNixEmptyPattern
	CodeNixRedundantPatternBind
	CodeNixUnquotedURI
	CodeNixDeprecatedToPath
	CodeNixBoolSimplification
	CodeNixUselessHasAttr
	CodeNixRepeatedKeys
	CodeNixEmptyListConcat
	CodeNixEmptyInherit
	CodeNixUnusedUnderscore
	CodeNixUsedUnderscore
	CodeNixImpureInFlake
	CodeNixUnpinnedFetch
	CodeNixRecOverride
	CodeNixModuleRecursion
	CodeNixTopLevelWith
	CodeNixStoreCopy
	CodeNixPkgsLib
	CodeNixUnusedFlakeInput
	CodeNixFollowsMissingInput
	CodeNixMissingNixpkgsFollows
)

const (
	CodeHCLSyntax finding.Code = finding.HCLBase + 1 + iota
	CodeHCLDuplicateAttribute
	CodeHCLDuplicateBlock
	CodeHCLUnknownVariable
	CodeHCLUnknownTarget
	CodeHCLUnknownFunction
	CodeHCLFunctionArguments
	CodeHCLCircular
)

var Checks = map[finding.Code]rule.Spec{
	CodeJustSyntax:              {Severity: finding.SeverityError},
	CodeJustUnknownRecipe:       {Severity: finding.SeverityError},
	CodeJustUnknownVariable:     {Severity: finding.SeverityError},
	CodeJustUnknownFunction:     {Severity: finding.SeverityError},
	CodeJustFunctionArguments:   {Severity: finding.SeverityError},
	CodeJustDependencyArguments: {Severity: finding.SeverityError},
	CodeJustUnknownSetting:      {Severity: finding.SeverityError},
	CodeJustUnknownAttribute:    {Severity: finding.SeverityError},
	CodeJustDuplicateRecipe:     {Severity: finding.SeverityError},
	CodeJustDuplicateVariable:   {Severity: finding.SeverityError},
	CodeJustDuplicateAlias:      {Severity: finding.SeverityError},
	CodeJustCircular:            {Severity: finding.SeverityError},
	CodeJustUnusedParameter:     {Severity: finding.SeverityInfo, Tag: finding.TagUnnecessary},
	CodeJustUnusedVariable:      {Severity: finding.SeverityInfo, Tag: finding.TagUnnecessary},
	CodeJustDuplicateSetting:    {Severity: finding.SeverityError},
	CodeJustSettingValue:        {Severity: finding.SeverityError},
	CodeJustUnknownModule:       {Severity: finding.SeverityError},
	CodeJustMissingFile:         {Severity: finding.SeverityError},
	CodeJustParameterOrder:      {Severity: finding.SeverityError},
	CodeJustAttributeArguments:  {Severity: finding.SeverityError},
	CodeJustIndentation:         {Severity: finding.SeverityError},
	CodeJustDeprecated:          {Severity: finding.SeverityWarning, Tag: finding.TagDeprecated},
	CodeJustNeedsSetting:        {Severity: finding.SeverityError},
	CodeJustAbsentModule:        {Severity: finding.SeverityWarning},
	CodeJustDuplicateFunction:   {Severity: finding.SeverityError},
	CodeJustConstContext:        {Severity: finding.SeverityError},

	CodeMakeSyntax:                {Severity: finding.SeverityError},
	CodeMakeConditional:           {Severity: finding.SeverityError},
	CodeMakeDefine:                {Severity: finding.SeverityError},
	CodeMakeRecipePrefix:          {Severity: finding.SeverityError},
	CodeMakeRecipeOutsideRule:     {Severity: finding.SeverityError},
	CodeMakeUndefinedVariable:     {Severity: finding.SeverityInfo},
	CodeMakeRecursiveVariable:     {Severity: finding.SeverityError},
	CodeMakePhonyWithoutRule:      {Severity: finding.SeverityWarning},
	CodeMakeDuplicateRecipe:       {Severity: finding.SeverityWarning},
	CodeMakeUnknownFunction:       {Severity: finding.SeverityWarning},
	CodeMakeFunctionArguments:     {Severity: finding.SeverityError},
	CodeMakeUnterminatedReference: {Severity: finding.SeverityError},
	CodeMakeMissingInclude:        {Severity: finding.SeverityError},
	CodeMakeUnusedVariable:        {Severity: finding.SeverityInfo, Tag: finding.TagUnnecessary},

	CodeMakeDeferredUnterminatedReference: {Severity: finding.SeverityWarning},
	CodeMakePatternMismatch:               {Severity: finding.SeverityWarning},
	CodeMakeNotPhony:                      {Severity: finding.SeverityWarning},

	CodeDockerSyntax:                    {Severity: finding.SeverityError},
	CodeDockerUnknownInstruction:        {Severity: finding.SeverityError},
	CodeDockerUnknownFlag:               {Severity: finding.SeverityError},
	CodeDockerJSONArgsRecommended:       {Severity: finding.SeverityWarning},
	CodeDockerUnknownStage:              {Severity: finding.SeverityInfo},
	CodeDockerUndefinedVariable:         {Severity: finding.SeverityWarning},
	CodeDockerDuplicateStage:            {Severity: finding.SeverityWarning},
	CodeDockerUnusedArg:                 {Severity: finding.SeverityInfo, Tag: finding.TagUnnecessary},
	CodeDockerStageNameCasing:           {Severity: finding.SeverityWarning},
	CodeDockerFromAsCasing:              {Severity: finding.SeverityWarning},
	CodeDockerEmptyContinuation:         {Severity: finding.SeverityWarning},
	CodeDockerInstructionCasing:         {Severity: finding.SeverityWarning},
	CodeDockerReservedStageName:         {Severity: finding.SeverityWarning},
	CodeDockerMaintainerDeprecated:      {Severity: finding.SeverityWarning, Tag: finding.TagDeprecated},
	CodeDockerWorkdirRelative:           {Severity: finding.SeverityWarning},
	CodeDockerMultipleInstructions:      {Severity: finding.SeverityWarning},
	CodeDockerLegacyKeyValue:            {Severity: finding.SeverityWarning},
	CodeDockerSecretInArgOrEnv:          {Severity: finding.SeverityWarning},
	CodeDockerExposeProtoCasing:         {Severity: finding.SeverityWarning},
	CodeDockerExposeInvalidFormat:       {Severity: finding.SeverityWarning},
	CodeDockerInvalidDefaultArgInFrom:   {Severity: finding.SeverityWarning},
	CodeDockerConstantPlatform:          {Severity: finding.SeverityWarning},
	CodeDockerRedundantTargetPlatform:   {Severity: finding.SeverityWarning},
	CodeDockerStageUsedBeforeDefinition: {Severity: finding.SeverityError},

	CodeNixSyntax:                 {Severity: finding.SeverityError},
	CodeNixUndefinedVariable:      {Severity: finding.SeverityError},
	CodeNixDuplicateAttribute:     {Severity: finding.SeverityError},
	CodeNixDuplicateFormal:        {Severity: finding.SeverityError},
	CodeNixUnusedLet:              {Severity: finding.SeverityInfo, Tag: finding.TagUnnecessary},
	CodeNixUnusedArgument:         {Severity: finding.SeverityInfo, Tag: finding.TagUnnecessary},
	CodeNixUnusedFormal:           {Severity: finding.SeverityInfo, Tag: finding.TagUnnecessary},
	CodeNixUselessParens:          {Severity: finding.SeverityInfo, Tag: finding.TagUnnecessary},
	CodeNixRedundantIf:            {Severity: finding.SeverityInfo, Tag: finding.TagUnnecessary},
	CodeNixRedundantRec:           {Severity: finding.SeverityInfo, Tag: finding.TagUnnecessary},
	CodeNixSpelledInherit:         {Severity: finding.SeverityInfo},
	CodeNixOrIdentifier:           {Severity: finding.SeverityWarning},
	CodeNixEmptyBinding:           {Severity: finding.SeverityInfo, Tag: finding.TagUnnecessary},
	CodeNixUnescapedAntiquotation: {Severity: finding.SeverityInfo, Optional: rule.OptionalUnescapedAntiquotations},

	CodeNixBoolComparison:        {Severity: finding.SeverityInfo},
	CodeNixManualInheritFrom:     {Severity: finding.SeverityInfo},
	CodeNixLegacyLet:             {Severity: finding.SeverityWarning, Tag: finding.TagDeprecated},
	CodeNixCollapsibleLet:        {Severity: finding.SeverityInfo},
	CodeNixEtaReduction:          {Severity: finding.SeverityInfo, Optional: rule.OptionalEtaReduction},
	CodeNixEmptyPattern:          {Severity: finding.SeverityInfo, Optional: rule.OptionalEmptyPattern},
	CodeNixRedundantPatternBind:  {Severity: finding.SeverityInfo, Tag: finding.TagUnnecessary},
	CodeNixUnquotedURI:           {Severity: finding.SeverityInfo, Tag: finding.TagDeprecated},
	CodeNixDeprecatedToPath:      {Severity: finding.SeverityWarning, Tag: finding.TagDeprecated},
	CodeNixBoolSimplification:    {Severity: finding.SeverityInfo},
	CodeNixUselessHasAttr:        {Severity: finding.SeverityInfo},
	CodeNixRepeatedKeys:          {Severity: finding.SeverityInfo, Optional: rule.OptionalRepeatedKeys},
	CodeNixEmptyListConcat:       {Severity: finding.SeverityInfo, Tag: finding.TagUnnecessary},
	CodeNixEmptyInherit:          {Severity: finding.SeverityInfo, Tag: finding.TagUnnecessary},
	CodeNixUnusedUnderscore:      {Severity: finding.SeverityInfo, Tag: finding.TagUnnecessary},
	CodeNixUsedUnderscore:        {Severity: finding.SeverityInfo, Optional: rule.OptionalUsedUnderscore},
	CodeNixImpureInFlake:         {Severity: finding.SeverityWarning},
	CodeNixUnpinnedFetch:         {Severity: finding.SeverityWarning},
	CodeNixRecOverride:           {Severity: finding.SeverityWarning},
	CodeNixModuleRecursion:       {Severity: finding.SeverityWarning},
	CodeNixTopLevelWith:          {Severity: finding.SeverityInfo, Optional: rule.OptionalTopLevelWith},
	CodeNixStoreCopy:             {Severity: finding.SeverityInfo, Optional: rule.OptionalStoreCopy},
	CodeNixPkgsLib:               {Severity: finding.SeverityInfo, Optional: rule.OptionalPkgsLib},
	CodeNixUnusedFlakeInput:      {Severity: finding.SeverityInfo, Tag: finding.TagUnnecessary},
	CodeNixFollowsMissingInput:   {Severity: finding.SeverityWarning},
	CodeNixMissingNixpkgsFollows: {Severity: finding.SeverityInfo, Optional: rule.OptionalMissingNixpkgsFollows},

	CodeHCLSyntax:             {Severity: finding.SeverityError},
	CodeHCLDuplicateAttribute: {Severity: finding.SeverityError},
	CodeHCLDuplicateBlock:     {Severity: finding.SeverityWarning},
	CodeHCLUnknownVariable:    {Severity: finding.SeverityError},
	CodeHCLUnknownTarget:      {Severity: finding.SeverityError},
	CodeHCLUnknownFunction:    {Severity: finding.SeverityError},
	CodeHCLFunctionArguments:  {Severity: finding.SeverityError},
	CodeHCLCircular:           {Severity: finding.SeverityError},
}

func Finding(code finding.Code, span textspan.Span, message string) finding.Finding {
	m, ok := SpecOf(code)
	if !ok {
		panic("hostcheck: " + code.String() + " is not a host language check")
	}
	return finding.Finding{Code: code, Severity: m.Severity, Tag: m.Tag, Span: span, Message: message}
}

// Keeps reports whether the profile shows a finding of a host language check.
func Keeps(p rule.Profile, f finding.Finding) bool {
	m, _ := SpecOf(f.Code)
	return p.Keeps(f, m, false)
}

func SpecOf(code finding.Code) (rule.Spec, bool) {
	if m, ok := Checks[code]; ok {
		return m, true
	}
	m, ok := HadolintChecks[code]
	return m, ok
}
