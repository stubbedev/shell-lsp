package completion

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/directive"
	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/ide/hover"
	"github.com/stubbedev/shell-lsp/internal/shell/lint"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

const directiveTriggers = "=,"

func directiveTrigger(trigger string) bool {
	return trigger != "" && strings.Contains(directiveTriggers, trigger)
}

func directiveCompletion(in Input) (Result, bool, error) {
	text := in.Tree.Text()
	offset := in.Offset
	for _, comment := range in.Tree.Comments {
		if !comment.Span.HasByteBefore(offset) {
			continue
		}
		cursor, ok := directive.CursorAt(text[comment.Span.Start:comment.Span.End], offset-comment.Span.Start)
		if !ok {
			return Result{}, false, nil
		}
		c := completer{Input: in, shell: in.Tree.Shell}
		start, end := comment.Span.Start+cursor.Start, comment.Span.Start+cursor.End
		if cursor.Slot == directive.SlotValue && cursor.Key.List() {
			if dash := strings.LastIndexByte(text[start:offset], char.Minus); dash >= 0 {
				start += dash + 1
			}
		}
		c.site = site{prefix: text[start:offset], replace: textspan.Span{Start: start, End: offset}, wordEnd: end}
		result, err := c.directiveItems(cursor, text[end:])
		return result, true, err
	}
	return Result{}, false, nil
}

func (c completer) directiveItems(cursor directive.Cursor, after string) (Result, error) {
	if cursor.Slot == directive.SlotKey {
		return Result{Items: c.directiveKeys(strings.HasPrefix(after, "="))}, nil
	}
	switch cursor.Key.Value() {
	case directive.Codes:
		return Result{Items: c.checkCodes(cursor.Others)}, nil
	case directive.OptionalChecks:
		return Result{Items: c.optionalChecks(cursor.Others)}, nil
	case directive.ShellName:
		return Result{Items: c.shellNames()}, nil
	case directive.Boolean:
		return Result{Items: c.choices("true", "false")}, nil
	case directive.File:
		return c.paths(false)
	case directive.Directory:
		paths, err := c.paths(true)
		paths.Items = append(c.choices(directive.ScriptDir), paths.Items...)
		return paths, err
	}
	panic(fmt.Sprintf("completion: directive key %s has no value kind", cursor.Key))
}

func (c completer) directiveKeys(hasEquals bool) []Item {
	var items []Item
	i := 0
	for key := range directive.Keys() {
		name := key.String()
		sort := strconv.Itoa(i)
		i++
		if !strings.HasPrefix(name, c.site.prefix) {
			continue
		}
		it := c.item(name, KindKey, sort)
		if !hasEquals {
			it.InsertText = name + "="
		}
		it.Documentation = key.Doc()
		items = append(items, it)
	}
	return items
}

func (c completer) checkCodes(listed []string) []Item {
	typed := strings.ToUpper(c.site.prefix)
	digits := typed != "" && parser.IsDigits(typed)
	var items []Item
	if !slices.Contains(listed, finding.All) && strings.HasPrefix(finding.All, c.site.prefix) {
		it := c.item(finding.All, KindValue, "0")
		it.Documentation = "Every check."
		items = append(items, it)
	}
	for _, info := range lint.Catalog() {
		label := info.Code.String()
		number := label[2:]
		matches := strings.HasPrefix(label, typed) || digits && strings.HasPrefix(number, typed)
		if !matches || listedCode(listed, info.Code) {
			continue
		}
		it := c.item(label, KindValue, "1")
		if digits {
			it.FilterText = number
		}
		it.Detail = info.Severity.String()
		it.LabelDetail = codeLabelDetail(info)
		it.Documentation = hover.CodeDoc(info)
		items = append(items, it)
	}
	return items
}

func listedCode(listed []string, code finding.Code) bool {
	return slices.ContainsFunc(listed, func(item string) bool {
		parsed, err := finding.ParseCode(item)
		return err == nil && parsed == code
	})
}

func codeLabelDetail(info lint.CodeInfo) string {
	switch {
	case info.Summary != "":
		return " " + info.Summary
	case info.Optional != "":
		return " optional: " + info.Optional
	}
	return ""
}

func (c completer) optionalChecks(listed []string) []Item {
	var items []Item
	names := []string{finding.All}
	for _, check := range lint.OptionalChecks() {
		names = append(names, check.Name)
	}
	for i, name := range names {
		if slices.Contains(listed, name) || !strings.HasPrefix(name, c.site.prefix) {
			continue
		}
		sort := "1"
		if i == 0 {
			sort = "0"
		}
		it := c.item(name, KindOption, sort)
		it.Documentation = hover.OptionalCheckDoc(name)
		items = append(items, it)
	}
	return items
}

func (c completer) shellNames() []Item {
	var items []Item
	for d := range dialect.All.Members() {
		name := d.String()
		if !strings.HasPrefix(name, c.site.prefix) {
			continue
		}
		it := c.item(name, KindValue, "1")
		it.Documentation = "Lint this file as " + name + "."
		items = append(items, it)
	}
	return items
}

func (c completer) choices(values ...string) []Item {
	var items []Item
	for i, value := range values {
		if strings.HasPrefix(value, c.site.prefix) {
			items = append(items, c.item(value, KindValue, strconv.Itoa(i)))
		}
	}
	return items
}
