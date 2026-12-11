package demo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/devenjarvis/docket/internal/config"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/repo"
)

var _ repo.Brancher = Checkout{}

// The scripted agent's commits when the user hands it acme/ledger#318 or
// acme/web-app#2230.
const (
	commitFix   = "demo-fix-rename-and-nil-map"
	commitMerge = "demo-merge-main-into-lib-dates"
)

// headFile is where the scripted agent says which commit it made, in a
// demo checkout's out directory: the demo has no git to ask.
const headFile = "demo-head"

var subjects = map[string]string{
	commitFix:   "Rename curMeta to currencyMeta and make the map before Refresh fills it",
	commitMerge: "Merge main into deven/lib-dates",
}

var patches = map[string]string{
	commitFix: `diff --git a/src/currency/cache.go b/src/currency/cache.go
--- a/src/currency/cache.go
+++ b/src/currency/cache.go
@@ -12,8 +12,8 @@ import (
-// curMeta holds the metadata loaded at startup.
-var curMeta map[string]Meta
+// currencyMeta holds the metadata loaded at startup.
+var currencyMeta map[string]Meta
@@ -17,9 +17,12 @@ func Refresh(db *sql.DB) error {
 	rows, err := db.Query(metaQuery)
 	if err != nil {
 		return err
 	}
+	if currencyMeta == nil {
+		currencyMeta = make(map[string]Meta)
+	}
 	for rows.Next() {
-		curMeta[m.Code] = m
+		currencyMeta[m.Code] = m
`,
	commitMerge: `diff --git a/src/components/DatePicker.tsx b/src/components/DatePicker.tsx
--- a/src/components/DatePicker.tsx
+++ b/src/components/DatePicker.tsx
@@ -1,6 +1,6 @@
-import { startOfDay, toUTC } from "./dateUtils";
+import { startOfDay, toUTC } from "../lib/dates";

 export function DatePicker(props: Props) {
-  const day = startOfDay(toUTC(props.value, props.zone));
+  const day = startOfDay(toUTC(props.value, props.zone ?? "UTC"));
`,
}

// PrepareBranch makes the checkout's directories. A demo checkout has no
// files and no git.
func (c Checkout) PrepareBranch(_ context.Context, pr model.PR, st model.MergeState) (repo.Branch, error) {
	b := repo.BranchLayout(c.Home, pr)
	_ = os.RemoveAll(b.Dir)
	for _, d := range []string{b.Work, b.Scratch, b.Out} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return b, err
		}
	}
	b.Start = pr.HeadSHA
	b.Remote = "https://github.com/" + st.HeadRepo + ".git"
	return b, nil
}

// Head is the commit the scripted agent said it made, or the start.
func (Checkout) Head(_ context.Context, b repo.Branch) (string, error) {
	if sha, err := os.ReadFile(filepath.Join(b.Out, headFile)); err == nil {
		if s := strings.TrimSpace(string(sha)); s != "" {
			return s, nil
		}
	}
	return b.Start, nil
}

// OnTop accepts the scripted agent's commits, which is all a demo branch
// ever holds.
func (Checkout) OnTop(_ context.Context, b repo.Branch, sha string) bool {
	return sha == b.Start || strings.HasPrefix(sha, "demo-")
}

func (Checkout) Log(_ context.Context, _ repo.Branch, from, to string) ([]model.RunCommit, error) {
	if to == from {
		return nil, nil
	}
	return []model.RunCommit{{SHA: to, Subject: subjects[to]}}, nil
}

// Uncommitted is false: the scripted agent only ever "commits".
func (Checkout) Uncommitted(context.Context, repo.Branch) (bool, error) { return false, nil }

func (Checkout) CommitAll(context.Context, repo.Branch, string) (string, error) {
	return "", errors.New("the demo cannot commit")
}

func (Checkout) Patch(_ context.Context, _ repo.Branch, _, to string) (string, error) {
	if p, ok := patches[to]; ok {
		return p, nil
	}
	return "", fmt.Errorf("the demo has no commit %s", to)
}

// Push moves the demo pull request's head, and the checks start again. They
// pass once the nil map is fixed and fail until then.
func (c Checkout) Push(_ context.Context, _ repo.Branch, pr model.PR, from, to string) error {
	in := GitHub{Home: c.Home}.state()
	in.mu.Lock()
	defer in.mu.Unlock()
	o := in.find(pr.Owner, pr.Repo, pr.Number)
	if o == nil {
		return errors.New("only your own pull requests can be pushed to in the demo")
	}
	if o.pr.HeadSHA != from {
		return fmt.Errorf("%w: the demo branch is at %s", repo.ErrMoved, o.pr.HeadSHA)
	}
	switch to {
	case commitFix:
		o.fixed = true
	case commitMerge:
		o.st.Mergeable, o.st.MergeStateStatus = "MERGEABLE", "BLOCKED"
	}
	o.pr.HeadSHA = to
	for i := range o.checks {
		o.checks[i].Status, o.checks[i].Conclusion, o.checks[i].StartedAt, o.checks[i].CompletedAt = "IN_PROGRESS", "", time.Now(), time.Time{}
	}
	o.rerunAt = time.Now()
	o.touch()
	return config.WriteJSON(filepath.Join(c.Home, "posted", fmt.Sprintf("push-%s-%d-%d.json", pr.Repo, pr.Number, time.Now().UnixNano())), map[string]string{"to": to})
}

func (Checkout) ReleaseBranch(_ context.Context, _ model.PR, b repo.Branch) {
	_ = os.RemoveAll(b.Dir)
}
