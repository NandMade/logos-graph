package curriculum

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/BurntSushi/toml"
)

// LoadDir reads every *.toml file under dir (recursively) as one Node each.
func LoadDir(dir string) ([]*Node, error) {
	return LoadFS(os.DirFS(dir))
}

// LoadFS is LoadDir over any fs.FS (handy for tests and embedding).
// Unknown keys are errors: a typo like `befor` must not silently vanish.
func LoadFS(fsys fs.FS) ([]*Node, error) {
	var nodes []*Node
	var errs []error
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || path.Ext(p) != ".toml" || strings.HasPrefix(d.Name(), "_") {
			return nil
		}
		n, err := decodeNode(fsys, p)
		if err != nil {
			errs = append(errs, err)
			return nil
		}
		nodes = append(nodes, n)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return nodes, nil
}

func decodeNode(fsys fs.FS, p string) (*Node, error) {
	f, err := fsys.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var n Node
	md, err := toml.NewDecoder(f).Decode(&n)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	if und := md.Undecoded(); len(und) > 0 {
		keys := make([]string, len(und))
		for i, k := range und {
			keys[i] = k.String()
		}
		return nil, fmt.Errorf("%s: unknown keys: %s", p, strings.Join(keys, ", "))
	}
	n.SourceFile = p
	return &n, nil
}

// LoadAndValidate is the one-call path used by the server and CLI.
func LoadAndValidate(dir string) (*Curriculum, Report, error) {
	nodes, err := LoadDir(dir)
	if err != nil {
		return nil, Report{}, err
	}
	c, err := New(nodes)
	if err != nil {
		return nil, Report{}, err
	}
	return c, Validate(c), nil
}
