package project

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/files/editorconfig"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/format"
)

const shellVariant = "shell_variant"

type Settings struct {
	Style  format.Style
	Ignore bool
}

type Resolution struct {
	dialect.Detection
	Settings Settings
}

// Detect resolves only the shell of a script, so that a formatting setting
// which makes no sense keeps nobody from reading it.
func Detect(resolver *editorconfig.Resolver, path string, forced *dialect.Detection, in dialect.Input) (dialect.Detection, error) {
	detection, _, err := detect(resolver, path, forced, in)
	return detection, err
}

func Resolve(resolver *editorconfig.Resolver, path string, forced *dialect.Detection, in dialect.Input) (Resolution, error) {
	detection, props, err := detect(resolver, path, forced, in)
	r := Resolution{Detection: detection}
	if err != nil {
		return r, err
	}
	if r.Settings, err = FromEditorConfig(props); err != nil {
		return r, invalid(path, err)
	}
	return r, nil
}

func detect(resolver *editorconfig.Resolver, path string, forced *dialect.Detection, in dialect.Input) (dialect.Detection, editorconfig.Properties, error) {
	detection := dialect.Resolve(forced, in)
	if path == "" {
		return detection, nil, nil
	}
	props, err := resolver.Properties(path, []string{"shell", detection.Dialect.String()})
	if err != nil {
		return detection, nil, err
	}
	name, ok := props[shellVariant]
	if !ok {
		return detection, props, nil
	}
	shell, known := dialect.ShellFromName(name)
	if !known {
		return detection, nil, invalid(path, fmt.Errorf("%s = %s: want one of %s", shellVariant, name, strings.Join(dialect.ShellNames(), ", ")))
	}
	if forced == nil {
		detection = dialect.Resolve(&dialect.Detection{Shell: shell, Source: dialect.SourceEditorConfig, Evidence: name}, in)
	}
	return detection, props, nil
}

func invalid(path string, err error) error {
	return fmt.Errorf("%s settings for %s: %w", editorconfig.FileName, path, err)
}

func FromEditorConfig(props editorconfig.Properties) (Settings, error) {
	var s Settings
	for _, flag := range []struct {
		key string
		dst **bool
	}{
		{"binary_next_line", &s.Style.BinaryNextLine},
		{"switch_case_indent", &s.Style.SwitchCaseIndent},
		{"space_redirects", &s.Style.SpaceRedirects},
		{"keep_padding", &s.Style.KeepPadding},
		{"function_next_line", &s.Style.FunctionNextLine},
		{"simplify", &s.Style.Simplify},
		{"minify", &s.Style.Minify},
	} {
		value, ok := props[flag.key]
		if !ok {
			continue
		}
		b, err := parseFlag(flag.key, value)
		if err != nil {
			return Settings{}, err
		}
		*flag.dst = &b
	}
	if value, ok := props["ignore"]; ok {
		ignore, err := parseFlag("ignore", value)
		if err != nil {
			return Settings{}, err
		}
		s.Ignore = ignore
	}
	indent, err := parseIndent(props["indent_style"], props["indent_size"])
	if err != nil {
		return Settings{}, err
	}
	s.Style.Indent = indent
	return s, nil
}

func parseFlag(key, value string) (bool, error) {
	switch strings.ToLower(value) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, fmt.Errorf("%s = %s: want true or false", key, value)
}

func parseIndent(style, size string) (*uint, error) {
	tabs := uint(0)
	switch strings.ToLower(style) {
	case "tab":
		return &tabs, nil
	case "", "space":
	default:
		return nil, fmt.Errorf("indent_style = %s: want tab or space", style)
	}
	switch {
	case size == "":
		return nil, nil
	case strings.EqualFold(size, "tab"):
		return &tabs, nil
	}
	n, err := strconv.ParseUint(size, 10, 32)
	if err != nil {
		return nil, fmt.Errorf("indent_size = %s: want a number of spaces or tab", size)
	}
	spaces := uint(n)
	return &spaces, nil
}
