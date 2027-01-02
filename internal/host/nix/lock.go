package nix

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/stubbedev/shell-lsp/internal/host/nix/nixeval"
)

const (
	LockFileName    = "flake.lock"
	storeDirectory  = "/nix/store"
	lockedName      = "source"
	narHashPrefix   = "sha256-"
	storeHashLength = 20
	storeAlphabet   = "0123456789abcdfghijklmnpqrsvwxyz"
)

type flakeLock struct {
	Root  string              `json:"root"`
	Nodes map[string]lockNode `json:"nodes"`

	follows *nixeval.Follows
}

type lockNode struct {
	Inputs map[string]json.RawMessage `json:"inputs"`
	Locked struct {
		NarHash      string `json:"narHash"`
		Dir          string `json:"dir"`
		Rev          string `json:"rev"`
		LastModified int64  `json:"lastModified"`
	} `json:"locked"`
}

func parseFlakeLock(data []byte) (flakeLock, bool) {
	var lock flakeLock
	if err := json.Unmarshal(data, &lock); err != nil {
		return flakeLock{}, false
	}
	lock.follows = nixeval.NewFollows(lock.Root, func(node string) map[string]json.RawMessage { return lock.Nodes[node].Inputs })
	_, known := lock.Nodes[lock.Root]
	return lock, known
}

func (l flakeLock) nodeOf(reference json.RawMessage) (lockNode, bool) {
	name, err := l.follows.Node(reference)
	if err != nil {
		return lockNode{}, false
	}
	node, known := l.Nodes[name]
	return node, known
}

func (l flakeLock) sourceOf(input string) (string, bool) {
	reference, listed := l.Nodes[l.Root].Inputs[input]
	if !listed {
		return "", false
	}
	node, known := l.nodeOf(reference)
	if !known {
		return "", false
	}
	store, ok := storePath(node.Locked.NarHash)
	if !ok {
		return "", false
	}
	return path.Join(store, node.Locked.Dir), true
}

const lockedRevLength = 12

func (l flakeLock) describe(input string) (string, bool) {
	reference, listed := l.Nodes[l.Root].Inputs[input]
	if !listed {
		return "", false
	}
	node, known := l.nodeOf(reference)
	if !known {
		return "", false
	}
	parts := []string{"Locked"}
	if rev := node.Locked.Rev; rev != "" {
		parts = append(parts, "at `"+rev[:min(len(rev), lockedRevLength)]+"`")
	}
	if node.Locked.LastModified > 0 {
		parts = append(parts, "from "+time.Unix(node.Locked.LastModified, 0).UTC().Format(time.DateOnly))
	}
	if source, stored := l.sourceOf(input); stored {
		parts = append(parts, "in `"+source+"`")
	}
	if len(parts) == 1 {
		return "", false
	}
	return strings.Join(parts, " "), true
}

func storePath(narHash string) (string, bool) {
	encoded, tagged := strings.CutPrefix(narHash, narHashPrefix)
	if !tagged {
		return "", false
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", false
	}
	fingerprint := "source:sha256:" + hex.EncodeToString(raw) + ":" + storeDirectory + ":" + lockedName
	digest := sha256.Sum256([]byte(fingerprint))
	var folded [storeHashLength]byte
	for i, b := range digest {
		folded[i%storeHashLength] ^= b
	}
	return storeDirectory + "/" + storeBase32(folded) + "-" + lockedName, true
}

func storeBase32(hash [storeHashLength]byte) string {
	const bits = 5
	length := (len(hash)*8-1)/bits + 1
	var out strings.Builder
	out.Grow(length)
	for n := length - 1; n >= 0; n-- {
		bit := n * bits
		i, shift := bit/8, uint(bit%8)
		v := uint(hash[i]) >> shift
		if i+1 < len(hash) {
			v |= uint(hash[i+1]) << (8 - shift)
		}
		out.WriteByte(storeAlphabet[v&31])
	}
	return out.String()
}

func dirOf(file string) string {
	if InStore(file) {
		return path.Dir(file)
	}
	return filepath.Dir(file)
}

func joinedTo(dir, rest string) string {
	if InStore(dir) {
		return path.Join(dir, rest)
	}
	return filepath.Join(dir, rest)
}

func absolute(file string) bool {
	return filepath.IsAbs(file) || strings.HasPrefix(filepath.ToSlash(file), "/")
}

func Within(dir, file string) string {
	switch {
	case InStore(file):
		return path.Clean(file)
	case absolute(file):
		return filepath.Clean(file)
	}
	return joinedTo(dir, file)
}
