package cli

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/zeroflow/esphome-sil/internal/apperr"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
)

// libraryRoots lists the fan library directories a fitted file must not be written into (D-09): the
// directory SIL_FAN_DIR names when it is set and exists, and every directory A/fans that holds embed.go (the
// shipped library of a checkout), found by walking up from the process working directory, from the
// directory of out and from the directory it resolves to. Every root is absolute with its symlinks evaluated; the list has no duplicates.
func libraryRoots(out string) []string {
	var roots []string
	add := func(dir string) {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return
		}
		real, err := filepath.EvalSymlinks(abs)
		if err != nil {
			return
		}
		for _, r := range roots {
			if r == real {
				return
			}
		}
		roots = append(roots, real)
	}
	if dir := os.Getenv(fanlib.EnvFanDir); dir != "" {
		add(dir)
	}
	walk := func(from string) {
		abs, err := filepath.Abs(from)
		if err != nil {
			return
		}
		for a := abs; ; a = filepath.Dir(a) {
			if _, err := os.Stat(filepath.Join(a, "fans", "embed.go")); err == nil {
				add(filepath.Join(a, "fans"))
			}
			if filepath.Dir(a) == a {
				return
			}
		}
	}
	if wd, err := os.Getwd(); err == nil {
		walk(wd)
	}
	walk(filepath.Dir(out))
	if resolved, err := resolvePath(out); err == nil { // the real location, when out goes through a symlink
		walk(filepath.Dir(resolved))
	}
	return roots
}

// resolvePath makes out absolute and evaluates the symlinks of its deepest existing ancestor (out itself
// when it exists), then joins the part that does not exist yet. A path through a symlink into a directory
// therefore resolves to the directory's real location even when the file or its subdirectories are new.
func resolvePath(out string) (string, error) {
	abs, err := filepath.Abs(out)
	if err != nil {
		return "", err
	}
	rest := ""
	for p := abs; ; p = filepath.Dir(p) {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(real, rest), nil
		}
		if filepath.Dir(p) == p {
			return abs, nil
		}
		rest = filepath.Join(filepath.Base(p), rest)
	}
}

// inside reports whether path is root or lies below it (path and root are both resolved).
func inside(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// checkLibraryPath refuses out when it resolves, symlinks evaluated, to a fan library root or anything below
// one (D-09, T-06-10): the active SIL_FAN_DIR and the fans directory of a checkout. A fitted file is promoted
// into the library by a reviewed change, never by the fit itself.
func checkLibraryPath(out string) error {
	resolved, err := resolvePath(out)
	if err != nil {
		return apperr.Failed("invalid_argument", "cannot resolve --out: "+err.Error(), map[string]any{"out": out})
	}
	for _, root := range libraryRoots(out) {
		if inside(root, resolved) {
			return apperr.Failed("library_write_refused",
				"refusing to write "+out+" inside the fan library "+root+"; promote a fitted file by a reviewed change, or pass --force-library",
				map[string]any{"out": out, "library": root})
		}
	}
	return nil
}

// outInput names one file a command reads, by the role it plays (for example "recording" or "base"), so a
// refusal can say which input --out collided with.
type outInput struct {
	role string
	path string
}

// checkOutNotInput refuses out when it is the same file as one of the command's own inputs (W4, WR-01). A
// recording is the evidence a fitted file's recording_sha256 points to and from Phase 7 on it costs bench
// time, so `fit rec.ndjson --out rec.ndjson` must never replace it: writeFileAtomic renames over whatever is
// at out. The comparison is os.SameFile on os.Stat of both paths, so a symlink to the input, a hard link to
// it and another spelling of its path (dir/./rec.ndjson) are all refused. An out that does not exist yet
// cannot be an input and passes; an input with an empty path (an option not given) or one that cannot be
// stat'ed is skipped, its own read fails later with its own code. The check runs before any input is read,
// and --force-library does not bypass it (D-09 only lifts the library guard).
//
// The window between this check and the rename is accepted (T-06-30): a local single-user tool, and whoever
// can swap files in the user's directory can already overwrite them.
func checkOutNotInput(out string, inputs ...outInput) error {
	outInfo, err := os.Stat(out)
	if err != nil {
		return nil // out does not exist (or cannot be read): it is not an input
	}
	for _, in := range inputs {
		if in.path == "" {
			continue
		}
		inInfo, err := os.Stat(in.path)
		if err != nil {
			continue
		}
		if os.SameFile(outInfo, inInfo) {
			return apperr.Failed("input_write_refused",
				"refusing to write --out "+out+": it is the "+in.role+" file this command reads ("+in.path+"); choose another path",
				map[string]any{"out": out, "input": in.path, "role": in.role})
		}
	}
	return nil
}
