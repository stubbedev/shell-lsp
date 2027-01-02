package nixeval

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type lockedFlake struct {
	ref       string
	storePath string
	trees     string
}

type metadata struct {
	Locked *struct {
		Dir string `json:"dir"`
	} `json:"locked"`
}

func parseMetadata(data []byte) (string, error) {
	var parsed metadata
	if err := json.Unmarshal(data, &parsed); err != nil {
		return "", fmt.Errorf("parsing nix flake metadata output: %w", err)
	}
	if parsed.Locked == nil {
		return "", errors.New("parsing nix flake metadata output: no locked reference")
	}
	return parsed.Locked.Dir, nil
}

type prefetched struct {
	StorePath string `json:"storePath"`
	Hash      string `json:"hash"`
}

func parsePrefetch(data []byte, dir string) (lockedFlake, error) {
	var parsed prefetched
	if err := json.Unmarshal(data, &parsed); err != nil {
		return lockedFlake{}, fmt.Errorf("parsing nix flake prefetch output: %w", err)
	}
	if parsed.StorePath == "" || parsed.Hash == "" {
		return lockedFlake{}, errors.New("parsing nix flake prefetch output: no store path or NAR hash")
	}
	return lockedFlake{ref: lockedRef(parsed.StorePath, parsed.Hash, dir), storePath: parsed.StorePath}, nil
}

func parseSystem(data []byte) (string, error) {
	system := strings.TrimSpace(string(data))
	if system == "" {
		return "", errors.New("parsing nix config show system output: it is empty")
	}
	return system, nil
}

func parseNames(data []byte) ([]string, error) {
	names := []string{}
	if err := json.Unmarshal(data, &names); err != nil {
		return nil, fmt.Errorf("parsing attribute names: %w", err)
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

func withPrefix(sorted []string, prefix string) []string {
	start, _ := slices.BinarySearch(sorted, prefix)
	end := start
	for end < len(sorted) && strings.HasPrefix(sorted[end], prefix) {
		end++
	}
	return slices.Clone(sorted[start:end])
}

type Declaration struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

type Package struct {
	Name        string
	Version     string
	Description string
	Declaration Declaration
}

type rawPackage struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Position    string `json:"position"`
}

func parsePackage(data []byte) (*Package, error) {
	var raw *rawPackage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parsing package description: %w", err)
	}
	if raw == nil {
		return nil, nil
	}
	return &Package{Name: raw.Name, Version: raw.Version, Description: raw.Description, Declaration: parsePosition(raw.Position)}, nil
}

func parseDeclaration(data []byte) (*Declaration, error) {
	var declaration *Declaration
	if err := json.Unmarshal(data, &declaration); err != nil {
		return nil, fmt.Errorf("parsing an attribute's position: %w", err)
	}
	return declaration, nil
}

func parsePosition(position string) Declaration {
	file, number, found := strings.CutLast(position, ":")
	if !found {
		return Declaration{File: position}
	}
	line, err := strconv.Atoi(number)
	if err != nil {
		return Declaration{File: position}
	}
	return Declaration{File: file, Line: line}
}

type SourceKind int

const (
	SourceNixOS SourceKind = iota
	SourceHomeManager
	SourceFlakeParts
)

func (k SourceKind) String() string {
	return [...]string{SourceNixOS: "NixOS configuration", SourceHomeManager: "home-manager configuration", SourceFlakeParts: "flake-parts evaluation"}[k]
}

func (k SourceKind) evalName() string {
	return [...]string{SourceNixOS: "nixos", SourceHomeManager: "home-manager", SourceFlakeParts: "flake-parts"}[k]
}

type OptionSource struct {
	Kind SourceKind
	Name string
}

func parseSources(data []byte) ([]OptionSource, error) {
	var raw struct {
		NixOS       []string `json:"nixos"`
		HomeManager []string `json:"home-manager"`
		FlakeParts  bool     `json:"flake-parts"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parsing option sources: %w", err)
	}
	slices.Sort(raw.NixOS)
	slices.Sort(raw.HomeManager)
	sources := make([]OptionSource, 0, len(raw.NixOS)+len(raw.HomeManager)+1)
	for _, name := range raw.NixOS {
		sources = append(sources, OptionSource{Kind: SourceNixOS, Name: name})
	}
	for _, name := range raw.HomeManager {
		sources = append(sources, OptionSource{Kind: SourceHomeManager, Name: name})
	}
	if raw.FlakeParts {
		sources = append(sources, OptionSource{Kind: SourceFlakeParts})
	}
	return sources, nil
}
