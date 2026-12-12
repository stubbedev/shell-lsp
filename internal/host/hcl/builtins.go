package hcl

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/host/model"
)

const (
	blockTarget   = "target"
	blockGroup    = "group"
	blockVariable = "variable"
	blockFunction = "function"
	blockValidate = "validation"

	attrInherits     = "inherits"
	attrTargets      = "targets"
	attrContexts     = "contexts"
	attrMatrix       = "matrix"
	attrDefault      = "default"
	attrDescription  = "description"
	attrType         = "type"
	attrParams       = "params"
	attrVariadic     = "variadic_params"
	attrResult       = "result"
	attrCondition    = "condition"
	attrErrorMessage = "error_message"
	targetTraversal  = "target"
	targetContextTag = "target:"
)

type blockSpec struct {
	signature  string
	doc        string
	attributes []string
}

var bakeBlocks = map[string]blockSpec{
	blockTarget: {
		signature: `target "name" { ... }`,
		doc:       "A build: the context, Dockerfile, arguments and outputs of one image. `docker buildx bake name` builds it.",
		attributes: []string{
			"annotations", "args", "attest", "cache-from", "cache-to", "call", "context", attrContexts, attrDescription, "dockerfile",
			"dockerfile-inline", "entitlements", "extra-hosts", attrInherits, "labels", attrMatrix, "name", "network", "no-cache",
			"no-cache-filter", "output", "platforms", "pull", "secret", "shm-size", "ssh", "tags", "target", "ulimits",
		},
	},
	blockGroup: {
		signature:  `group "name" { targets = [...] }`,
		doc:        "A set of targets and groups built together; `default` is built when no target is named.",
		attributes: []string{attrTargets, attrDescription},
	},
	blockVariable: {
		signature:  `variable "NAME" { default = ... }`,
		doc:        "A value the file can use as `NAME` or `${NAME}`; an environment variable of the same name overrides the default.",
		attributes: []string{attrDefault, attrDescription, attrType},
	},
	blockFunction: {
		signature:  `function "name" { params = [...] result = ... }`,
		doc:        "A function of the file, called as `name(...)`.",
		attributes: []string{attrParams, attrVariadic, attrResult},
	},
	blockValidate: {
		signature:  "validation { condition = ... error_message = ... }",
		doc:        "A check of a variable: bake fails with `error_message` when `condition` is false.",
		attributes: []string{attrCondition, attrErrorMessage},
	},
}

var topLevelBlocks = []string{blockTarget, blockGroup, blockVariable, blockFunction}

var bakeAttributes = map[string]string{
	"annotations":       "Annotations added to the image index or manifests, as `type:key=value` strings.",
	"args":              "Build arguments, as a map of names to values.",
	"attest":            "Attestations to add, such as `type=sbom` or `type=provenance,mode=max`.",
	"cache-from":        "External caches to import, such as `type=registry,ref=...`.",
	"cache-to":          "Where to export the build cache, such as `type=gha,mode=max`.",
	"call":              "The frontend method to run instead of building, such as `check` or `outline`.",
	"context":           "The build context: a directory, a Git URL or a tarball URL. Defaults to the directory of the file.",
	attrContexts:        "Named contexts for the Dockerfile, as a map of names to directories, `docker-image://` references or `target:name`.",
	attrDescription:     "A description shown in listings.",
	"dockerfile":        "The Dockerfile, relative to the context. Defaults to `Dockerfile`.",
	"dockerfile-inline": "The Dockerfile itself, as a string, instead of a file.",
	"entitlements":      "Extra privileges the build may use, such as `network.host`.",
	"extra-hosts":       "Host names to add to `/etc/hosts` during the build, as a map of names to addresses.",
	attrInherits:        "Targets whose attributes this target starts from, in order; its own attributes win.",
	"labels":            "Image labels, as a map of names to values.",
	attrMatrix:          "A map of names to lists; the target is built once for every combination, with each name usable as a variable.",
	"name":              "The name of each target a `matrix` creates, usually built from the matrix variables.",
	"network":           "The network for `RUN` instructions: `default`, `none` or `host`.",
	"no-cache":          "Build without the cache when true.",
	"no-cache-filter":   "Stages built without the cache.",
	"output":            "Where the result goes, such as `type=docker` or `type=registry`.",
	"platforms":         "The platforms to build for, such as `linux/amd64`.",
	"pull":              "Always pull the base images when true.",
	"secret":            "Secrets the build can mount, such as `id=npm,src=.npmrc`.",
	"shm-size":          "The size of `/dev/shm` for `RUN` instructions, such as `128m`.",
	"ssh":               "SSH agent sockets or keys the build can use, such as `default`.",
	"tags":              "The image names and tags to give the result.",
	"target":            "The Dockerfile stage to build.",
	"ulimits":           "Resource limits for `RUN` instructions, such as `nofile=1024:1024`.",
	attrTargets:         "The targets and groups the group builds.",
	attrDefault:         "The value used when no environment variable of the same name is set.",
	attrType:            "The type the value must have, such as `string`, `bool` or `list(string)`.",
	attrParams:          "The names of the parameters, as a list of bare names.",
	attrVariadic:        "The name of a parameter that collects the remaining arguments as a list.",
	attrResult:          "The expression the function returns; the parameters are usable in it.",
	attrCondition:       "An expression that must be true for the value of the variable to be accepted.",
	attrErrorMessage:    "The message bake fails with when the condition is false.",
}

var bakeVariables = map[string]string{
	"BAKE_CMD_CONTEXT":    "The build context of the bake command itself, such as a Git URL given on the command line.",
	"BAKE_LOCAL_PLATFORM": "The platform of the machine running bake, such as `linux/amd64`.",
}

type function struct {
	params string
	doc    string
}

var bakeFunctions = map[string]function{
	"absolute":               {"number", "The number without its sign."},
	"add":                    {"a, b", "The sum of two numbers."},
	"and":                    {"a, b", "Whether both booleans are true."},
	"base64decode":           {"string", "Decodes a Base64 string."},
	"base64encode":           {"string", "Encodes a string as Base64."},
	"basename":               {"path", "The last element of a path."},
	"bcrypt":                 {"string, cost", "A bcrypt hash of a string; the cost is optional."},
	"byteslen":               {"buffer", "The number of bytes of a buffer."},
	"can":                    {"expression", "Whether the expression evaluates without an error."},
	"ceil":                   {"number", "The smallest whole number at least as large."},
	"chomp":                  {"string", "The string without trailing newlines."},
	"chunklist":              {"list, size", "The list split into lists of at most `size` elements."},
	"cidrhost":               {"prefix, hostnum", "The address of a host within a CIDR prefix."},
	"cidrnetmask":            {"prefix", "The netmask of an IPv4 CIDR prefix."},
	"cidrsubnet":             {"prefix, newbits, netnum", "A subnet of a CIDR prefix."},
	"cidrsubnets":            {"prefix, newbits", "Consecutive subnets of a CIDR prefix, one per `newbits` argument."},
	"coalesce":               {"values", "The first argument that is neither null nor empty."},
	"coalescelist":           {"lists", "The first argument that is a non-empty list."},
	"compact":                {"list", "The list without empty strings."},
	"concat":                 {"lists", "The lists joined into one."},
	"contains":               {"list, value", "Whether the list holds the value."},
	"convert":                {"value, type", "The value converted to a type."},
	"csvdecode":              {"string", "A list of maps from CSV text with a header line."},
	"dirname":                {"path", "The path without its last element."},
	"distinct":               {"list", "The list without repeated elements."},
	"divide":                 {"a, b", "The quotient of two numbers."},
	"element":                {"list, index", "The element at an index, wrapping around the end."},
	"equal":                  {"a, b", "Whether two values are equal."},
	"flatten":                {"list", "Nested lists turned into one flat list."},
	"floor":                  {"number", "The largest whole number at most as large."},
	"format":                 {"format, args", "A string built from a format and arguments, like `printf`."},
	"formatdate":             {"format, timestamp", "An RFC 3339 timestamp in another format."},
	"formatlist":             {"format, args", "A list of strings built from a format and list arguments."},
	"greaterthan":            {"a, b", "Whether `a` is greater than `b`."},
	"greaterthanorequalto":   {"a, b", "Whether `a` is at least `b`."},
	"hasindex":               {"collection, key", "Whether a collection has an index or key."},
	"homedir":                {"", "The home directory of the user running bake."},
	"indent":                 {"spaces, string", "The string with every line but the first indented."},
	"index":                  {"collection, key", "The element of a collection at an index or key."},
	"indexof":                {"list, value", "The index of the first element equal to the value."},
	"int":                    {"number", "The number without its fractional part."},
	"join":                   {"separator, lists", "The elements of lists joined by a separator."},
	"jsondecode":             {"string", "The value a JSON string encodes."},
	"jsonencode":             {"value", "The value as a JSON string."},
	"keys":                   {"map", "The keys of a map, sorted."},
	"length":                 {"collection", "The number of elements or characters."},
	"lessthan":               {"a, b", "Whether `a` is less than `b`."},
	"lessthanorequalto":      {"a, b", "Whether `a` is at most `b`."},
	"log":                    {"number, base", "The logarithm of a number."},
	"lookup":                 {"map, key, default", "The value of a key in a map, or the default."},
	"lower":                  {"string", "The string in lower case."},
	"max":                    {"numbers", "The largest number."},
	"md5":                    {"string", "The MD5 hash of a string, in hexadecimal."},
	"merge":                  {"maps", "The maps merged into one; later keys win."},
	"min":                    {"numbers", "The smallest number."},
	"modulo":                 {"a, b", "The remainder of dividing two numbers."},
	"multiply":               {"a, b", "The product of two numbers."},
	"negate":                 {"number", "The number with its sign flipped."},
	"not":                    {"value", "The opposite of a boolean."},
	"notequal":               {"a, b", "Whether two values differ."},
	"or":                     {"a, b", "Whether either boolean is true."},
	"parseint":               {"string, base", "The integer a string spells in a base."},
	"pow":                    {"number, power", "A number raised to a power."},
	"range":                  {"start, limit, step", "A list of numbers; start and step are optional."},
	"regex":                  {"pattern, string", "The first match of a regular expression."},
	"regex_replace":          {"string, pattern, replacement", "The string with every match of a regular expression replaced."},
	"regexall":               {"pattern, string", "Every match of a regular expression."},
	"replace":                {"string, substring, replacement", "The string with every occurrence of a substring replaced."},
	"reverse":                {"string", "The characters of a string in reverse order."},
	"reverselist":            {"list", "The elements of a list in reverse order."},
	"rsadecrypt":             {"ciphertext, privatekey", "Decrypts Base64 ciphertext with an RSA private key."},
	"sanitize":               {"string", "The string with every character that is not a letter or digit replaced by `_`."},
	"setintersection":        {"sets", "The elements every set holds."},
	"setproduct":             {"sets", "Every combination of one element from each set."},
	"setsubtract":            {"a, b", "The elements of `a` that `b` does not hold."},
	"setsymmetricdifference": {"sets", "The elements exactly one of the sets holds."},
	"setunion":               {"sets", "The elements any of the sets holds."},
	"sha1":                   {"string", "The SHA-1 hash of a string, in hexadecimal."},
	"sha256":                 {"string", "The SHA-256 hash of a string, in hexadecimal."},
	"sha512":                 {"string", "The SHA-512 hash of a string, in hexadecimal."},
	"signum":                 {"number", "-1, 0 or 1 by the sign of the number."},
	"slice":                  {"list, start, end", "The elements from `start` up to `end`."},
	"sort":                   {"list", "A list of strings in lexical order."},
	"split":                  {"separator, string", "The parts of a string between separators."},
	"strlen":                 {"string", "The number of characters of a string."},
	"substr":                 {"string, offset, length", "Part of a string."},
	"subtract":               {"a, b", "The difference of two numbers."},
	"timeadd":                {"timestamp, duration", "An RFC 3339 timestamp moved by a duration such as `1h`."},
	"timestamp":              {"", "The current time as an RFC 3339 timestamp in UTC."},
	"title":                  {"string", "The string with the first letter of every word in upper case."},
	"trim":                   {"string, characters", "The string without the given characters at either end."},
	"trimprefix":             {"string, prefix", "The string without a prefix."},
	"trimspace":              {"string", "The string without white space at either end."},
	"trimsuffix":             {"string, suffix", "The string without a suffix."},
	"try":                    {"expressions", "The value of the first expression that evaluates without an error."},
	"upper":                  {"string", "The string in upper case."},
	"urlencode":              {"string", "The string escaped for use in a URL."},
	"uuidv4":                 {"", "A random UUID."},
	"uuidv5":                 {"namespace, name", "A name-based UUID."},
	"values":                 {"map", "The values of a map, in the order of its sorted keys."},
	"zipmap":                 {"keys, values", "A map built from a list of keys and a list of values."},
}

func params(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(text, ", ")
}

func attributeDoc(name string) string {
	var in []string
	for block, spec := range bakeBlocks {
		if slices.Contains(spec.attributes, name) {
			in = append(in, "`"+block+"`")
		}
	}
	slices.Sort(in)
	return bakeAttributes[name] + " In " + strings.Join(in, " and ") + " blocks."
}

var Builtins = func() model.Builtins {
	var keywords, attributes, functions, variables []model.Builtin
	for name, spec := range bakeBlocks {
		keywords = append(keywords, model.Builtin{Name: name, Kind: model.KindKeyword, Signature: spec.signature, Doc: spec.doc, Arity: model.NoArity})
	}
	for name := range bakeAttributes {
		attributes = append(attributes, model.Builtin{Name: name, Kind: model.KindAttribute, Signature: name + " = ...", Doc: attributeDoc(name), Arity: model.NoArity})
	}
	for name, f := range bakeFunctions {
		functions = append(functions, model.Builtin{Name: name, Kind: model.KindFunction, Signature: name + "(" + f.params + ")", Params: params(f.params), Doc: f.doc, Arity: model.NoArity})
	}
	for name, doc := range bakeVariables {
		variables = append(variables, model.Builtin{Name: name, Kind: model.KindVariable, Signature: name, Doc: doc + " Set by bake.", Arity: model.NoArity})
	}
	return model.NewBuiltins(keywords, attributes, functions, variables)
}()
