package hostcheck

import (
	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
)

const (
	DL1001 finding.Code = finding.HadolintBase + 1001
	DL3001 finding.Code = finding.HadolintBase + 3001
	DL3002 finding.Code = finding.HadolintBase + 3002
	DL3003 finding.Code = finding.HadolintBase + 3003
	DL3004 finding.Code = finding.HadolintBase + 3004
	DL3006 finding.Code = finding.HadolintBase + 3006
	DL3007 finding.Code = finding.HadolintBase + 3007
	DL3008 finding.Code = finding.HadolintBase + 3008
	DL3009 finding.Code = finding.HadolintBase + 3009
	DL3010 finding.Code = finding.HadolintBase + 3010
	DL3011 finding.Code = finding.HadolintBase + 3011
	DL3013 finding.Code = finding.HadolintBase + 3013
	DL3014 finding.Code = finding.HadolintBase + 3014
	DL3015 finding.Code = finding.HadolintBase + 3015
	DL3016 finding.Code = finding.HadolintBase + 3016
	DL3018 finding.Code = finding.HadolintBase + 3018
	DL3019 finding.Code = finding.HadolintBase + 3019
	DL3020 finding.Code = finding.HadolintBase + 3020
	DL3021 finding.Code = finding.HadolintBase + 3021
	DL3026 finding.Code = finding.HadolintBase + 3026
	DL3027 finding.Code = finding.HadolintBase + 3027
	DL3028 finding.Code = finding.HadolintBase + 3028
	DL3030 finding.Code = finding.HadolintBase + 3030
	DL3032 finding.Code = finding.HadolintBase + 3032
	DL3033 finding.Code = finding.HadolintBase + 3033
	DL3034 finding.Code = finding.HadolintBase + 3034
	DL3035 finding.Code = finding.HadolintBase + 3035
	DL3036 finding.Code = finding.HadolintBase + 3036
	DL3037 finding.Code = finding.HadolintBase + 3037
	DL3038 finding.Code = finding.HadolintBase + 3038
	DL3040 finding.Code = finding.HadolintBase + 3040
	DL3041 finding.Code = finding.HadolintBase + 3041
	DL3042 finding.Code = finding.HadolintBase + 3042
	DL3044 finding.Code = finding.HadolintBase + 3044
	DL3045 finding.Code = finding.HadolintBase + 3045
	DL3046 finding.Code = finding.HadolintBase + 3046
	DL3047 finding.Code = finding.HadolintBase + 3047
	DL3048 finding.Code = finding.HadolintBase + 3048
	DL3049 finding.Code = finding.HadolintBase + 3049
	DL3050 finding.Code = finding.HadolintBase + 3050
	DL3051 finding.Code = finding.HadolintBase + 3051
	DL3052 finding.Code = finding.HadolintBase + 3052
	DL3053 finding.Code = finding.HadolintBase + 3053
	DL3054 finding.Code = finding.HadolintBase + 3054
	DL3055 finding.Code = finding.HadolintBase + 3055
	DL3056 finding.Code = finding.HadolintBase + 3056
	DL3057 finding.Code = finding.HadolintBase + 3057
	DL3058 finding.Code = finding.HadolintBase + 3058
	DL3059 finding.Code = finding.HadolintBase + 3059
	DL3060 finding.Code = finding.HadolintBase + 3060
	DL3062 finding.Code = finding.HadolintBase + 3062
	DL4001 finding.Code = finding.HadolintBase + 4001
	DL4005 finding.Code = finding.HadolintBase + 4005
	DL4006 finding.Code = finding.HadolintBase + 4006
)

var HadolintChecks = map[finding.Code]rule.Spec{
	DL1001: {Severity: finding.SeverityInfo, Optional: rule.OptionalNoIgnorePragmas, Summary: "A `# hadolint ignore=` comment hides findings; the project asks for none."},
	DL3001: {Severity: finding.SeverityInfo, Summary: "RUN starts a tool meant for a running system, such as an editor or process viewer, which is no use while building."},
	DL3002: {Severity: finding.SeverityWarning, Summary: "The last USER of a stage is root, so the container runs with full privileges."},
	DL3003: {Severity: finding.SeverityWarning, Summary: "RUN changes directory with cd; WORKDIR sets the directory for every later instruction and is easier to follow."},
	DL3004: {Severity: finding.SeverityError, Summary: "RUN calls sudo, which builds already run as root do not need and which images rarely have configured."},
	DL3006: {Severity: finding.SeverityWarning, Summary: "FROM names an image without a tag or digest, so each build may start from a different image."},
	DL3007: {Severity: finding.SeverityWarning, Summary: "FROM uses the latest tag, which moves, so each build may start from a different image."},
	DL3008: {Severity: finding.SeverityWarning, Summary: "apt-get install lists a package without a version, so a rebuild may install a different one."},
	DL3009: {Severity: finding.SeverityInfo, Summary: "The package lists apt-get update downloads are left in the image."},
	DL3010: {Severity: finding.SeverityInfo, Summary: "An archive is copied in and then unpacked; ADD unpacks a local archive itself, in one layer."},
	DL3011: {Severity: finding.SeverityError, Summary: "EXPOSE names a port above 65535, which no protocol can use."},
	DL3013: {Severity: finding.SeverityWarning, Summary: "pip install lists a package without a version, so a rebuild may install a different one."},
	DL3014: {Severity: finding.SeverityWarning, Summary: "apt-get would stop to ask for confirmation, which fails a build; it needs -y."},
	DL3015: {Severity: finding.SeverityInfo, Summary: "apt-get install also installs recommended packages unless --no-install-recommends is given."},
	DL3016: {Severity: finding.SeverityWarning, Summary: "npm install lists a package without a version, so a rebuild may install a different one."},
	DL3018: {Severity: finding.SeverityWarning, Summary: "apk add lists a package without a version, so a rebuild may install a different one."},
	DL3019: {Severity: finding.SeverityInfo, Summary: "apk add keeps its package index in the image unless --no-cache is given."},
	DL3020: {Severity: finding.SeverityError, Summary: "ADD copies plain files or folders; COPY does that without ADD's URL and archive handling."},
	DL3021: {Severity: finding.SeverityError, Summary: "COPY with several sources needs a destination that ends in /."},
	DL3026: {Severity: finding.SeverityError, Summary: "FROM pulls an image from a registry that is not on the configured list of trusted registries."},
	DL3027: {Severity: finding.SeverityWarning, Summary: "RUN uses apt, whose interface is meant for people and may change; apt-get and apt-cache are stable."},
	DL3028: {Severity: finding.SeverityWarning, Summary: "gem install lists a gem without a version, so a rebuild may install a different one."},
	DL3030: {Severity: finding.SeverityWarning, Summary: "yum would stop to ask for confirmation, which fails a build; it needs -y."},
	DL3032: {Severity: finding.SeverityWarning, Summary: "The packages and metadata yum downloads are left in the image without yum clean all."},
	DL3033: {Severity: finding.SeverityWarning, Summary: "yum install lists a package without a version, so a rebuild may install a different one."},
	DL3034: {Severity: finding.SeverityWarning, Summary: "zypper would stop to ask for confirmation, which fails a build; it needs --non-interactive."},
	DL3035: {Severity: finding.SeverityWarning, Summary: "zypper dist-upgrade upgrades the whole base image; a newer base image does that reproducibly."},
	DL3036: {Severity: finding.SeverityWarning, Summary: "The packages and metadata zypper downloads are left in the image without zypper clean."},
	DL3037: {Severity: finding.SeverityWarning, Summary: "zypper install lists a package without a version, so a rebuild may install a different one."},
	DL3038: {Severity: finding.SeverityWarning, Summary: "dnf would stop to ask for confirmation, which fails a build; it needs -y."},
	DL3040: {Severity: finding.SeverityWarning, Summary: "The packages and metadata dnf downloads are left in the image without dnf clean all."},
	DL3041: {Severity: finding.SeverityWarning, Summary: "dnf install lists a package without a version, so a rebuild may install a different one."},
	DL3042: {Severity: finding.SeverityWarning, Summary: "pip install keeps the packages it downloads in a cache inside the image unless --no-cache-dir is given."},
	DL3044: {Severity: finding.SeverityError, Summary: "ENV reads a variable that the same ENV sets, which Docker expands to its earlier value."},
	DL3045: {Severity: finding.SeverityWarning, Summary: "COPY copies to a relative path while no WORKDIR is set, so the base image decides where it lands."},
	DL3046: {Severity: finding.SeverityWarning, Summary: "useradd with a large UID and without -l writes a huge sparse lastlog file into the image."},
	DL3047: {Severity: finding.SeverityInfo, Summary: "wget prints a progress bar line by line into the build log unless told to be quieter."},
	DL3048: {Severity: finding.SeverityStyle, Summary: "A label key breaks Docker's naming guidelines for label keys."},
	DL3049: {Severity: finding.SeverityInfo, Summary: "The image lacks a label the configured label schema requires."},
	DL3050: {Severity: finding.SeverityInfo, Summary: "A label is not in the configured label schema, which is strict."},
	DL3051: {Severity: finding.SeverityWarning, Summary: "A label the label schema names is empty."},
	DL3052: {Severity: finding.SeverityWarning, Summary: "A label the label schema types as url is not an absolute URL."},
	DL3053: {Severity: finding.SeverityWarning, Summary: "A label the label schema types as rfc3339 is not an RFC 3339 date and time."},
	DL3054: {Severity: finding.SeverityWarning, Summary: "A label the label schema types as spdx is not an SPDX license expression."},
	DL3055: {Severity: finding.SeverityWarning, Summary: "A label the label schema types as hash is not a git commit hash."},
	DL3056: {Severity: finding.SeverityWarning, Summary: "A label the label schema types as semver is not a semantic version."},
	DL3057: {Severity: finding.SeverityInfo, Optional: rule.OptionalRequireHealthcheck, Summary: "A stage has no HEALTHCHECK, so Docker cannot tell whether its container works."},
	DL3058: {Severity: finding.SeverityWarning, Summary: "A label the label schema types as email is not an email address."},
	DL3059: {Severity: finding.SeverityInfo, Summary: "Consecutive RUN instructions each add a layer; joining them with && makes one."},
	DL3060: {Severity: finding.SeverityInfo, Summary: "The yarn cache is left in the image without yarn cache clean."},
	DL3062: {Severity: finding.SeverityWarning, Summary: "go install names a module without a version, so a rebuild may build a different one."},
	DL4001: {Severity: finding.SeverityWarning, Summary: "A stage downloads with both wget and curl; one tool is enough."},
	DL4005: {Severity: finding.SeverityWarning, Summary: "RUN replaces /bin/sh with a link; SHELL changes the shell of later instructions without touching the image."},
	DL4006: {Severity: finding.SeverityWarning, Summary: "A pipeline in RUN succeeds when its last command does, hiding a failure earlier in the pipe, unless pipefail is set."},
}
