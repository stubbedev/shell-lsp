package dialect

import "testing"

func TestChoose(t *testing.T) {
	t.Parallel()

	setting := func(d Dialect, evidence string) Detection {
		return Detection{Dialect: d, Source: SourceHostSetting, Evidence: evidence}
	}
	byDefault := Detection{Dialect: Posix, Source: SourceHostDefault, Evidence: "tool"}
	for _, tt := range []struct {
		name    string
		scripts []Detection
		want    Detection
	}{
		{"nothing to choose from", nil, byDefault},
		{
			"the widest shell of the larger family",
			[]Detection{setting(Posix, "sh"), setting(Zsh, "zsh"), setting(Bash, "bash")},
			setting(Bash, "bash"),
		},
		{
			"the first script that names the shared shell",
			[]Detection{setting(Ksh, "a"), setting(Ksh, "b")},
			setting(Ksh, "a"),
		},
	} {
		if got := Choose(tt.scripts, func(d Detection) Detection { return d }, "tool"); got != tt.want {
			t.Errorf("%s: Choose = %+v, want %+v", tt.name, got, tt.want)
		}
	}
}
