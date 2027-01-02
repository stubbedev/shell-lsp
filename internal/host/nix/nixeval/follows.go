package nixeval

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

type lockInput struct{ node, input string }

// Follows finds the nodes that the input references of a flake.lock lead to,
// reading each input once however many others follow it.
type Follows struct {
	root   string
	inputs func(node string) map[string]json.RawMessage

	mu    sync.Mutex
	known map[lockInput]string
	open  map[lockInput]bool
}

func NewFollows(root string, inputs func(node string) map[string]json.RawMessage) *Follows {
	return &Follows{root: root, inputs: inputs, known: map[lockInput]string{}, open: map[lockInput]bool{}}
}

func (f *Follows) Node(reference json.RawMessage) (string, error) {
	var node string
	if json.Unmarshal(reference, &node) == nil {
		return node, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.follow(reference)
}

func (f *Follows) follow(reference json.RawMessage) (string, error) {
	var node string
	if json.Unmarshal(reference, &node) == nil {
		return node, nil
	}
	var path []string
	if err := json.Unmarshal(reference, &path); err != nil {
		return "", fmt.Errorf("parsing a flake.lock input: %w", err)
	}
	current := f.root
	for _, name := range path {
		next, err := f.nodeAt(lockInput{node: current, input: name})
		if err != nil {
			return "", err
		}
		current = next
	}
	return current, nil
}

func (f *Follows) nodeAt(at lockInput) (string, error) {
	if found, ok := f.known[at]; ok {
		return found, nil
	}
	reference, ok := f.inputs(at.node)[at.input]
	if !ok {
		return "", fmt.Errorf("flake.lock follows the missing input %q of node %q", at.input, at.node)
	}
	if f.open[at] {
		return "", errors.New("the follows of flake.lock form a cycle")
	}
	f.open[at] = true
	defer delete(f.open, at)
	found, err := f.follow(reference)
	if err != nil {
		return "", err
	}
	f.known[at] = found
	return found, nil
}
