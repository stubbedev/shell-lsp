package dialect

import "iter"

// Language describes a shell language variant to use when tokenizing and
// parsing shell code.
type Language int

const (
	// LangBash corresponds to the GNU Bash language, as described in its
	// manual at https://www.gnu.org/software/bash/manual/bash.html.
	//
	// We currently follow Bash version 5.2.
	//
	// Its string representation is "bash".
	LangBash Language = 1 << iota

	// LangPOSIX corresponds to the POSIX Shell language, as described at
	// https://pubs.opengroup.org/onlinepubs/9699919799/utilities/V3_chap02.html.
	//
	// The words `[[`, `]]`, `select`, and `function`, which POSIX says may be
	// reserved with unspecified results, are rejected at the start of a command,
	// as they are reserved in the other dialects.
	//
	// Its string representation is "posix" or "sh".
	LangPOSIX

	// LangMirBSDKorn corresponds to the MirBSD Korn Shell, also known as
	// mksh, as described at http://www.mirbsd.org/htman/i386/man1/mksh.htm.
	// Note that it shares some features with Bash, due to the shared
	// ancestry that is ksh.
	//
	// We currently follow mksh version 59.
	//
	// Its string representation is "mksh".
	LangMirBSDKorn

	// LangBats corresponds to the Bash Automated Testing System language,
	// as described at https://github.com/bats-core/bats-core. Note that
	// it's just a small extension of the Bash language.
	//
	// Its string representation is "bats".
	LangBats

	// LangZsh corresponds to the Z shell, as described at https://www.zsh.org/.
	//
	// We currently follow Zsh version 5.9.
	//
	// Its string representation is "zsh".
	LangZsh

	// LangKsh93 corresponds to the AT&T Korn Shell 93, as described in its
	// manual at https://github.com/ksh93/ksh/blob/dev/src/cmd/ksh93/sh.1.
	// It shares most of its features with [LangMirBSDKorn], given their
	// shared ancestry, and adds its own, such as compound variables.
	//
	// We currently follow ksh 93u+m.
	//
	// Its string representation is "ksh93".
	LangKsh93

	// LangBashPOSIX is the grammar of [LangBash] read with the rules of POSIX,
	// as sh does where the two conflict. Unlike
	// [LangPOSIX], it still has a tree for what POSIX lacks.
	//
	// Its string representation is "sh".
	LangBashPOSIX

	// LangDash corresponds to the Debian Almquist Shell. Like
	// [LangBashPOSIX], it has a tree for what the shell lacks.
	//
	// Its string representation is "dash".
	LangDash

	// LangBusybox corresponds to BusyBox ash. Like [LangBashPOSIX], it has a
	// tree for what the shell lacks.
	//
	// Its string representation is "busybox".
	LangBusybox

	LangAll = LangBash | LangPOSIX | LangMirBSDKorn | LangBats | LangZsh | LangKsh93 | LangAsPOSIX

	// LangKshLike contains the Korn shell variants.
	LangKshLike = LangMirBSDKorn | LangKsh93

	// LangAsPOSIX contains the grammars of Bash which are read with the rules
	// of POSIX.
	LangAsPOSIX = LangBashPOSIX | LangDash | LangBusybox

	// LangBashLike contains Bash plus all variants which are extensions of it.
	LangBashLike = LangBash | LangBats | LangAsPOSIX
)

func (l Language) String() string {
	if name, ok := languageNames[l]; ok {
		return name
	}
	return msgUnknownLanguage
}

func (l Language) In(l2 Language) bool {
	return l&l2 == l
}

func (l Language) Members() iter.Seq[Language] {
	return func(yield func(Language) bool) {
		for n := Language(1); n <= LangAll; n <<= 1 {
			if l&n == 0 {
				continue
			}
			if !yield(n) {
				return
			}
		}
	}
}

const (
	langNameBash    = "bash"
	langNamePOSIX   = "posix"
	langNameMksh    = "mksh"
	langNameBats    = "bats"
	langNameZsh     = "zsh"
	langNameKsh93   = "ksh93"
	langNameSh      = "sh"
	langNameDash    = "dash"
	langNameBusybox = "busybox"
)

const msgUnknownLanguage = "unknown shell language"

var languageNames = map[Language]string{
	LangBash:       langNameBash,
	LangPOSIX:      langNamePOSIX,
	LangMirBSDKorn: langNameMksh,
	LangBats:       langNameBats,
	LangZsh:        langNameZsh,
	LangKsh93:      langNameKsh93,
	LangBashPOSIX:  langNameSh,
	LangDash:       langNameDash,
	LangBusybox:    langNameBusybox,
}
