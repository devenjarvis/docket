package index

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// recentFile lists a repository's indexed commits, most recently used
// first. Docket keeps the order itself rather than reading it from file
// times, which can be too coarse to tell two commits apart.
const recentFile = "recent.json"

// The locks and busy commits of every Indexer in the process, by folder:
// two Indexers on the same Dir share them.
var (
	locksMu sync.Mutex
	locks   = map[string]*refLock{}
	busy    = map[string]map[string]int{} // repo folder -> commit -> calls using it
)

type refLock struct {
	sync.Mutex
	refs int
}

// lock holds the lock of a folder: a commit's, so one commit is indexed by
// one call at a time, or a repository's, for its recent.json. It returns
// the unlock.
func lock(dir string) func() {
	locksMu.Lock()
	l := locks[dir]
	if l == nil {
		l = &refLock{}
		locks[dir] = l
	}
	l.refs++
	locksMu.Unlock()
	l.Lock()
	return func() {
		l.Unlock()
		locksMu.Lock()
		if l.refs--; l.refs == 0 {
			delete(locks, dir)
		}
		locksMu.Unlock()
	}
}

// use marks the commit the repository's most recently used, and busy.
func (x *Indexer) use(repoDir, commit string) {
	locksMu.Lock()
	if busy[repoDir] == nil {
		busy[repoDir] = map[string]int{}
	}
	busy[repoDir][commit]++
	locksMu.Unlock()

	unlock := lock(repoDir)
	defer unlock()
	list := readRecent(repoDir)
	list = slices.DeleteFunc(list, func(c string) bool { return c == commit })
	list = append([]string{commit}, list...)
	x.writeRecent(repoDir, list)
}

// done ends a call's use of the commit, then deletes the indexes of every
// commit past the Keep most recently used, and of any commit not on the
// list, that no call is using.
func (x *Indexer) done(repoDir, commit string) {
	locksMu.Lock()
	if busy[repoDir][commit]--; busy[repoDir][commit] <= 0 {
		delete(busy[repoDir], commit)
	}
	if len(busy[repoDir]) == 0 {
		delete(busy, repoDir)
	}
	locksMu.Unlock()

	unlock := lock(repoDir)
	defer unlock()
	list := readRecent(repoDir)
	isBusy := func(c string) bool {
		locksMu.Lock()
		defer locksMu.Unlock()
		return busy[repoDir][c] > 0
	}
	var keep []string
	for i, c := range list {
		if i < Keep || isBusy(c) {
			keep = append(keep, c)
			continue
		}
		x.remove(filepath.Join(repoDir, c))
	}
	if len(keep) != len(list) {
		x.writeRecent(repoDir, keep)
	}
	// A commit folder the list does not name (a crash between the two)
	// is deleted too.
	entries, _ := os.ReadDir(repoDir)
	for _, en := range entries {
		if !en.IsDir() || slices.Contains(keep, en.Name()) || isBusy(en.Name()) {
			continue
		}
		x.remove(filepath.Join(repoDir, en.Name()))
	}
}

func (x *Indexer) remove(dir string) {
	if err := os.RemoveAll(dir); err != nil {
		x.logf("index: could not delete %s: %v", dir, err)
	}
}

func readRecent(repoDir string) []string {
	b, err := os.ReadFile(filepath.Join(repoDir, recentFile))
	if err != nil {
		return nil
	}
	var list []string
	if json.Unmarshal(b, &list) != nil {
		return nil
	}
	return slices.DeleteFunc(list, func(c string) bool {
		n, ok := safeName(c)
		return !ok || n != c
	})
}

// writeRecent writes the list through a temporary file, so a crash leaves
// the old list or the new one.
func (x *Indexer) writeRecent(repoDir string, list []string) {
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		x.logf("index: %v", err)
		return
	}
	b, _ := json.Marshal(list)
	f, err := os.CreateTemp(repoDir, ".recent-*")
	if err != nil {
		x.logf("index: %v", err)
		return
	}
	_, werr := f.Write(b)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(f.Name())
		x.logf("index: could not write %s", recentFile)
		return
	}
	if err := os.Rename(f.Name(), filepath.Join(repoDir, recentFile)); err != nil {
		_ = os.Remove(f.Name())
		x.logf("index: %v", err)
	}
}
