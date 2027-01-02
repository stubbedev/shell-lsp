// Copyright (c) 2025, Ville Skyttä <ville.skytta@iki.fi>
// See LICENSE for licensing information

package syntax

import (
	"strings"
	"testing"

	"github.com/go-quicktest/qt"
)

func TestShebang(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want bool
	}{
		{
			in:   "#!/usr/bin/env bash",
			want: true,
		},
		{
			in:   "#!/bin/bash",
			want: true,
		},
		{
			in:   "#!foo bar",
			want: false,
		},
		{
			in:   "#!/usr/bin/env -S zsh -f",
			want: true,
		},
		{
			in:   "#!/usr/bin/env -Sbash -e",
			want: true,
		},
		{
			in:   "#!/usr/bin/env -S\tbash",
			want: true,
		},
		{
			in:   "#!/usr/bin/env -S FOO=1 BAR= bash -e",
			want: true,
		},
		{
			in:   "#!/usr/bin/env --split-string=bash -e",
			want: true,
		},
		{
			in:   "#!/usr/bin/env --split-string=FOO=1 zsh",
			want: true,
		},
		{
			in:   "#!/usr/bin/env -S",
			want: false,
		},
		{
			// Without -S, env takes "FOO=1 bash" as a single assignment.
			in:   "#!/usr/bin/env FOO=1 bash",
			want: false,
		},
		{
			// Without "=", env takes "--split-string bash" as a single option.
			in:   "#!/usr/bin/env --split-string bash",
			want: false,
		},
		{
			in:   "#!/usr/bin/env -i bash",
			want: false,
		},
		{
			in:   "#!/bin/dash",
			want: true,
		},
		{
			in:   "#!/usr/bin/env dash",
			want: true,
		},
		{
			in:   "#!/bin/zsh",
			want: true,
		},
		{
			in:   "#! /bin/zsh true",
			want: true,
		},
		{
			in:   "#!  /bin/zsh",
			want: true,
		},
		{
			in:   "#!\t/bin/zsh",
			want: true,
		},
		{
			in:   "#!\f/bin/zsh",
			want: false,
		},
	}

	for _, test := range tests {
		name := strings.ReplaceAll(strings.ReplaceAll(test.in, "\f", "\\f"), "\t", "\\t")
		t.Run(name, func(t *testing.T) {
			qt.Assert(t, qt.Equals(shebangRe.MatchString(test.in), test.want))
		})
	}
}
