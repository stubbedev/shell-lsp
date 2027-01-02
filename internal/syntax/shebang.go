// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import "regexp"

const shebangPattern = `^#![ \t]*/(?:usr/)?bin/` +
	`(?:env[ \t]+(?:(?:-S|--split-string=)[ \t]*(?:[A-Za-z_]\w*=\S*[ \t]+)*)?)?` +
	`(?:sh|dash|bash|mksh|bats|zsh)(?:\s|$)`

var shebangRe = regexp.MustCompile(shebangPattern)
