package dialect

// Construct is a piece of shell syntax which only some languages have.
type Construct uint8

const (
	NoConstruct Construct = iota
	ArithmCommand
	PipeAll
	AnsiQuotes
	LocalizedQuotes
	DollarBracketArithm
	CaseFallthrough
	CaseContinue
	CaseResume
	ProcessSubstitution
	ElementRedirect
	LongDescriptors
	ParenEndsHeredoc
	EmptyList
	EmptyBranch
	EmptyCommand
	RepeatedBang
	StageBang
	LazyParamExpansion
	SlashStartsPattern
	LiteralOperandQuotes
	Namespaces
	ElementReferences
	RepeatedSubscripts
	KeySubscripts
	AppendAssignment
	ArrayElementIndexes
	QuotedFuncNames
	ComputedFuncNames
	SimpleFuncBody
	RedirectFuncBody
	TimedFuncBody
	PrefixedFuncBody
	CoprocFuncBody
	KeywordFuncBody
	BodylessFunctions
	BodylessFunctionKeyword
	CheckedLoopNames
	SpacedArrayAssignment
	ElementLists
	LetClause
	TimeClause
	CoprocClause
	CoprocessPipe
	TestNameRef
	TestModified
	DeclareBuiltin
	LocalBuiltin
	TypesetBuiltins
	NamerefBuiltin
	UnseparatedFunsubEnd
	DoubleBracketTest
	FunctionKeyword
	SelectLoop
	SubscriptFlags
	FloatArithmetic
	MathCalls
	UnsignedExpressions
	ReplyVarSubstitution
	CurrentShellSubstitution
	FileProcessSubstitution
	ExtendedGlobs
	ParamFlags
	ParamWidth
	IndirectExpansion
	ParamIsSet
	NamesPrefix
	Arrays
	DeclaredArrays
	ArrayBesideWords
	MultipleSubscripts
	SearchReplace
	Slicing
	CaseConversion
	ParamTransformation
	BashTransformation
	HashTransformation
	NestedParams
	ParamArgument
	VarRedirect
	RedirectBoth
	AppendBoth
	ZshRedirect
	Herestring
	AnonymousFunctions
	LeadingRedirect
	AlwaysBlock
	BraceLoop
	CStyleFor
	MultiNameFor
	CaseBrace
	RegexTest
	TestLineBreak
	MultiNameFunctions
	BashBuiltin
)

type constructSpec struct {
	name      string
	languages Language
}

// The constructs without a name are ones the parser never reports as missing,
// as the other languages read the same text as something else.
var constructs = [...]constructSpec{
	ArithmCommand:            {languages: LangBashLike | LangKshLike | LangZsh},
	PipeAll:                  {languages: LangBashLike | LangKshLike | LangZsh},
	AnsiQuotes:               {languages: LangBashLike | LangKshLike | LangZsh},
	LocalizedQuotes:          {languages: LangBashLike | LangKshLike},
	DollarBracketArithm:      {languages: LangBashLike | LangZsh},
	CaseFallthrough:          {languages: LangBashLike | LangKshLike | LangZsh},
	CaseContinue:             {name: featureTerminator, languages: LangBashLike | LangMirBSDKorn},
	CaseResume:               {languages: LangMirBSDKorn | LangZsh},
	ProcessSubstitution:      {languages: LangBashLike | LangZsh | LangKsh93},
	ElementRedirect:          {languages: LangBashLike},
	LongDescriptors:          {languages: LangBashLike&^LangDash | LangPOSIX},
	ParenEndsHeredoc:         {languages: LangKshLike},
	EmptyList:                {languages: LangMirBSDKorn | LangZsh},
	EmptyBranch:              {languages: LangZsh},
	EmptyCommand:             {languages: LangZsh | LangKsh93},
	RepeatedBang:             {languages: LangBashLike | LangKshLike},
	StageBang:                {languages: LangKshLike},
	LazyParamExpansion:       {languages: LangBashLike | LangPOSIX | LangMirBSDKorn},
	SlashStartsPattern:       {languages: LangBashLike},
	LiteralOperandQuotes:     {languages: LangPOSIX | LangAsPOSIX | LangMirBSDKorn | LangZsh},
	Namespaces:               {languages: LangKsh93 | LangZsh},
	ElementReferences:        {languages: LangBashLike | LangKsh93},
	RepeatedSubscripts:       {languages: LangBashLike | LangMirBSDKorn | LangKsh93},
	KeySubscripts:            {languages: LangBashLike | LangKshLike},
	AppendAssignment:         {languages: LangBashLike | LangKshLike | LangZsh},
	ArrayElementIndexes:      {languages: LangBashLike | LangZsh | LangKsh93},
	QuotedFuncNames:          {languages: LangKshLike | LangZsh},
	ComputedFuncNames:        {languages: LangZsh},
	SimpleFuncBody:           {languages: LangPOSIX | LangAsPOSIX | LangKshLike | LangZsh},
	RedirectFuncBody:         {languages: LangPOSIX | LangAsPOSIX | LangMirBSDKorn | LangZsh},
	TimedFuncBody:            {languages: LangPOSIX | LangAsPOSIX | LangMirBSDKorn | LangZsh},
	PrefixedFuncBody:         {languages: LangPOSIX | LangMirBSDKorn},
	CoprocFuncBody:           {languages: LangDash | LangBusybox},
	KeywordFuncBody:          {languages: LangBashLike | LangZsh},
	BodylessFunctions:        {languages: LangMirBSDKorn},
	BodylessFunctionKeyword:  {languages: LangZsh},
	CheckedLoopNames:         {languages: LangMirBSDKorn | LangZsh},
	SpacedArrayAssignment:    {languages: LangKshLike},
	ElementLists:             {languages: LangZsh | LangKsh93},
	LetClause:                {languages: LangBashLike | LangKshLike | LangZsh},
	TimeClause:               {languages: LangBashLike | LangKshLike | LangZsh},
	CoprocClause:             {languages: LangBashLike},
	CoprocessPipe:            {languages: LangKshLike},
	TestNameRef:              {languages: LangBashLike | LangKsh93},
	TestModified:             {languages: LangBashLike | LangZsh | LangKsh93},
	DeclareBuiltin:           {languages: LangBashLike | LangZsh},
	LocalBuiltin:             {languages: LangBashLike | LangMirBSDKorn | LangZsh},
	TypesetBuiltins:          {languages: LangBashLike | LangKshLike | LangZsh},
	NamerefBuiltin:           {languages: LangKshLike},
	UnseparatedFunsubEnd:     {languages: LangKshLike},
	DoubleBracketTest:        {name: featureTest, languages: LangBashLike | LangKshLike | LangZsh},
	FunctionKeyword:          {name: featureFunction, languages: LangBashLike | LangKshLike | LangZsh},
	SelectLoop:               {name: featureSelect, languages: LangBashLike | LangKshLike | LangZsh},
	SubscriptFlags:           {name: featureSubscriptFlags, languages: LangZsh},
	FloatArithmetic:          {name: featureFloat, languages: LangZsh | LangKsh93},
	MathCalls:                {name: featureMathCalls, languages: LangZsh | LangKsh93},
	UnsignedExpressions:      {name: featureUnsigned, languages: LangMirBSDKorn},
	ReplyVarSubstitution:     {name: featureReplyVar, languages: LangBashLike | LangMirBSDKorn},
	CurrentShellSubstitution: {name: featureReplyStdout, languages: LangBashLike | LangKshLike},
	FileProcessSubstitution:  {name: featureProcSubst, languages: LangZsh},
	ExtendedGlobs:            {name: featureExtGlob, languages: LangBashLike | LangKshLike},
	ParamFlags:               {name: featureParamFlags, languages: LangZsh},
	ParamWidth:               {name: featureParamWidth, languages: LangMirBSDKorn},
	IndirectExpansion:        {name: featureIndirect, languages: LangBashLike | LangKshLike},
	ParamIsSet:               {name: featureIsSet, languages: LangZsh},
	NamesPrefix:              {name: featureNamesPrefix, languages: LangBashLike | LangKsh93},
	Arrays:                   {name: featureArrays, languages: LangBashLike | LangKshLike | LangZsh},
	DeclaredArrays:           {name: featureDeclaredArrays, languages: LangBashLike | LangKsh93 | LangZsh},
	ArrayBesideWords:         {name: featureArrayBeside, languages: LangBashLike | LangKsh93 | LangZsh},
	MultipleSubscripts:       {name: featureSubscripts, languages: LangZsh},
	SearchReplace:            {name: featureReplace, languages: LangBashLike | LangKshLike | LangZsh},
	Slicing:                  {name: featureSlicing, languages: LangBashLike | LangKshLike | LangZsh},
	CaseConversion:           {name: featureParamOperator, languages: LangBashLike},
	ParamTransformation:      {name: featureParamOperator, languages: LangBashLike | LangMirBSDKorn},
	BashTransformation:       {name: featureParamOperator, languages: LangBashLike},
	HashTransformation:       {name: featureParamOperator, languages: LangMirBSDKorn},
	NestedParams:             {name: featureNestedParam, languages: LangZsh},
	ParamArgument:            {name: featureParamArg, languages: LangZsh},
	VarRedirect:              {name: featureVarRedirect, languages: LangBashLike | LangZsh | LangKsh93},
	RedirectBoth:             {name: featureRedirect, languages: LangBashLike | LangKshLike | LangZsh},
	AppendBoth:               {name: featureRedirect, languages: LangBashLike | LangMirBSDKorn | LangZsh},
	ZshRedirect:              {name: featureRedirect, languages: LangZsh},
	Herestring:               {name: featureHerestring, languages: LangBashLike | LangKshLike | LangZsh},
	AnonymousFunctions:       {name: featureAnonymousFunc, languages: LangZsh},
	LeadingRedirect:          {name: featureLeadingRedirect, languages: LangZsh},
	AlwaysBlock:              {name: featureAlways, languages: LangZsh},
	BraceLoop:                {name: featureBraceLoop, languages: LangBashLike | LangKshLike | LangZsh},
	CStyleFor:                {name: featureCStyleFor, languages: LangBashLike | LangZsh | LangKsh93},
	MultiNameFor:             {name: featureMultiNameFor, languages: LangZsh},
	CaseBrace:                {name: featureCaseBrace, languages: LangKshLike | LangZsh},
	RegexTest:                {name: featureRegexTest, languages: LangBashLike | LangZsh | LangKsh93},
	TestLineBreak:            {name: featureTestLineBreak, languages: LangZsh},
	MultiNameFunctions:       {name: featureMultiNameFunc, languages: LangZsh},
	BashBuiltin:              {name: featureBuiltin, languages: LangBashLike},
}

// Name describes the construct in an error, as a format for the arguments
// which the parser reports it with.
func (c Construct) Name() string { return constructs[c].name }

func (c Construct) Languages() Language { return constructs[c].languages }

const (
	featureSubscriptFlags  = "subscript flags"
	featureFloat           = "floating point arithmetic"
	featureMathCalls       = "math function calls"
	featureUnsigned        = "unsigned expressions"
	featureReplyVar        = "`${|stmts;}`"
	featureReplyStdout     = "`${ stmts;}`"
	featureProcSubst       = "%#q process substitutions"
	featureExtGlob         = "extended globs"
	featureParamFlags      = "parameter expansion flags"
	featureParamWidth      = "`${%%foo}`"
	featureIndirect        = "`${!foo}`"
	featureIsSet           = "`${+foo}`"
	featureNamesPrefix     = "`${!foo%s}`"
	featureArrays          = "arrays"
	featureDeclaredArrays  = "arrays in declarations"
	featureArrayBeside     = "arrays beside assignments or commands"
	featureSubscripts      = "multiple subscripts"
	featureReplace         = "search and replace"
	featureSlicing         = "slicing"
	featureParamOperator   = "this expansion operator"
	featureNestedParam     = "nested parameter expansions"
	featureParamArg        = "${name%sarg}"
	featureVarRedirect     = "`{varname}` redirects"
	featureRedirect        = "%#q redirects"
	featureTerminator      = "the case terminator %#q"
	featureHerestring      = "herestrings"
	featureTest            = "`[[ ]]` tests"
	featureFunction        = "`function` declarations"
	featureSelect          = "`select` loops"
	featureAnonymousFunc   = "anonymous functions"
	featureLeadingRedirect = "redirects before compound commands"
	featureAlways          = "`always` blocks"
	featureBraceLoop       = "%s loops with braces"
	featureCStyleFor       = "c-style fors"
	featureMultiNameFor    = "multi-name for loops"
	featureCaseBrace       = "`case i {`"
	featureRegexTest       = "regex tests"
	featureTestLineBreak   = "a line break %s in `[[ ]]`"
	featureMultiNameFunc   = "multi-name functions"
	featureBuiltin         = "the %#q builtin"
)
