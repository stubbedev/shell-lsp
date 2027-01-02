// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import "regexp"

var shebangRe = regexp.MustCompile(`^#![ \t]*/(?:usr/)?bin/` +
	`(?:env[ \t]+(?:(?:-S|--split-string=)[ \t]*(?:[A-Za-z_]\w*=\S*[ \t]+)*)?)?` +
	`(?:sh|dash|bash|mksh|bats|zsh)(?:\s|$)`)
