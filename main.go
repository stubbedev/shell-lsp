package main

import (
	"context"
	"fmt"
	"os"
	"runtime/debug"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/cli"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/jsonrpc"
	"github.com/stubbedev/shell-lsp/internal/editor/server"
)

var version = ""

const (
	batchGCPercent  = 200
	serverGCPercent = 100
)

func main() {
	paceCollector(batchGCPercent)
	version = resolvedVersion(version, debug.ReadBuildInfo)
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "shell-lsp: finding the working directory:", err)
		os.Exit(1)
	}
	os.Exit(cli.Run(environment(dir, server.CurrentProcess())))
}

func environment(dir string, process server.Process) cli.Env {
	return cli.Env{
		Args:       os.Args[1:],
		Stdin:      os.Stdin,
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
		Version:    version,
		Dir:        dir,
		Home:       process.Home,
		ConfigHome: process.ConfigHome,
		Git:        process.Git,
		PathDirs:   process.PathDirs(),
		Terminal:   terminal(os.Stdout) && os.Getenv("TERM") != "dumb",
		Serve: func() error {
			paceCollector(serverGCPercent)
			return server.New(jsonrpc.NewConn(os.Stdin, os.Stdout), version, process).Run(context.Background())
		},
	}
}

func paceCollector(percent int) {
	if _, chosen := os.LookupEnv("GOGC"); !chosen {
		debug.SetGCPercent(percent)
	}
}

func terminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func resolvedVersion(stamped string, buildInfo func() (*debug.BuildInfo, bool)) string {
	if stamped != "" {
		return stamped
	}
	if info, ok := buildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return "dev"
}
