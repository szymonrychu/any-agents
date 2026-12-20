package contract

import (
	"time"

	"github.com/szymonrychu/any-agents/internal/ops"
)

// ChangeState is where a proposed change is.
type ChangeState string

// The change states.
const (
	ChangePending    ChangeState = "pending"
	ChangeApproved   ChangeState = "approved"
	ChangePushing    ChangeState = "pushing"
	ChangePushed     ChangeState = "pushed"
	ChangeRejected   ChangeState = "rejected"
	ChangeSuperseded ChangeState = "superseded"
	ChangeStale      ChangeState = "stale"
	ChangeFailed     ChangeState = "failed"
)

// FileStatus is what happened to a file.
type FileStatus string

// The file statuses.
const (
	FileAdded    FileStatus = "added"
	FileModified FileStatus = "modified"
	FileDeleted  FileStatus = "deleted"
	FileRenamed  FileStatus = "renamed"
)

// Side is a side of a diff.
type Side string

// The sides.
const (
	SideOld Side = "old"
	SideNew Side = "new"
)

// LineKind is the kind of a diff line.
type LineKind string

// The line kinds.
const (
	LineContext LineKind = "context"
	LineAdd     LineKind = "add"
	LineDel     LineKind = "del"
)

// Commit is one commit of a change.
type Commit struct {
	SHA     string    `json:"sha" jsonschema:"commit id"`
	Subject string    `json:"subject" jsonschema:"first line of the message"`
	Author  string    `json:"author" jsonschema:"author name"`
	At      time.Time `json:"at" jsonschema:"commit time"`
}

// ChangeFile is one file of a change.
type ChangeFile struct {
	Path      string     `json:"path" jsonschema:"path in the new tree"`
	OldPath   string     `json:"old_path,omitempty" jsonschema:"path before a rename"`
	Status    FileStatus `json:"status" jsonschema:"what happened to the file"`
	Additions int        `json:"additions" jsonschema:"lines added"`
	Deletions int        `json:"deletions" jsonschema:"lines deleted"`
	Binary    bool       `json:"binary" jsonschema:"the file is binary: no hunks"`
	Generated bool       `json:"generated" jsonschema:"a hint from the name of the file alone that a tool may have written it: anybody can choose a name, so show its hunks like those of any other file"`
	TooLarge  bool       `json:"too_large" jsonschema:"the diff is too large to show: no hunks"`
	LFS       *ChangeLFS `json:"lfs,omitempty" jsonschema:"set when the file is a Git LFS object on either side: it has no hunks, and change_blob_get returns the object when it is small enough"`
}

// ChangeLFS is what a file of a change is as a Git LFS object.
type ChangeLFS struct {
	OldSize int64 `json:"old_size,omitempty" jsonschema:"bytes of the object before the change, absent when the file was not an LFS object"`
	NewSize int64 `json:"new_size,omitempty" jsonschema:"bytes of the object after the change, absent when the file is deleted or is no LFS object any more"`
}

// WarningCode says what a warning is about.
type WarningCode string

// The warning codes.
const (
	WarnForcePush    WarningCode = "force_push"
	WarnCI           WarningCode = "ci"
	WarnBidi         WarningCode = "bidi"
	WarnInvisible    WarningCode = "invisible"
	WarnSecret       WarningCode = "secret"
	WarnOnlyInCommit WarningCode = "only_in_commit"
	WarnSubmodule    WarningCode = "submodule"
	WarnSymlink      WarningCode = "symlink"
	WarnExecutable   WarningCode = "executable"
	WarnTooLarge     WarningCode = "too_large"
	WarnNotScanned   WarningCode = "not_scanned"
)

// LostCommit is a commit that a force push takes off the branch.
type LostCommit struct {
	SHA     string    `json:"sha" jsonschema:"commit id"`
	Subject string    `json:"subject" jsonschema:"first line of the message"`
	Author  string    `json:"author" jsonschema:"author name"`
	At      time.Time `json:"at" jsonschema:"commit time"`
	Foreign bool      `json:"foreign" jsonschema:"the commit did not come through the gate from this agent: somebody else pushed it, or it was pushed another way"`
}

// ChangeLost is what a force push takes off the branch.
type ChangeLost struct {
	Count   int          `json:"count" jsonschema:"commits of the old head that the new head does not have"`
	Foreign int          `json:"foreign" jsonschema:"how many of them did not come through the gate from this agent"`
	Commits []LostCommit `json:"commits" jsonschema:"the newest first, at most 50"`
}

// ChangeWarning is something a person should look at before they approve.
type ChangeWarning struct {
	Code    WarningCode `json:"code" jsonschema:"what it is about"`
	Message string      `json:"message" jsonschema:"the warning for a person"`
	Path    string      `json:"path,omitempty" jsonschema:"the file, when it is about one"`
	Line    int         `json:"line,omitempty" jsonschema:"line in that version of the file, when known"`
	Commit  string      `json:"commit,omitempty" jsonschema:"the commit that holds it, when the final state does not: pushing still publishes it"`
}

// WarningTotal is how many warnings of one kind there are.
type WarningTotal struct {
	Code  WarningCode `json:"code" jsonschema:"the kind"`
	Count int         `json:"count" jsonschema:"all warnings of the kind, also those that are not in the list"`
}

// HiddenPlace is a part of what a change pushes that nobody gets to see.
type HiddenPlace struct {
	Kind       string `json:"kind" jsonschema:"what it looks like, as in the marker [REDACTED:kind:characters] that stands for it, e.g. github or private-key; not_scanned for a file version that is too large to be searched, so anything in it may be hidden; binary for a file version with a NUL byte, whose content is never shown, with its size in bytes"`
	Characters int    `json:"characters" jsonschema:"how many characters are hidden, 0 when not known"`
	Path       string `json:"path,omitempty" jsonschema:"the file, when it is in one"`
	Line       int    `json:"line,omitempty" jsonschema:"line in that version of the file; absent when it is in the path or in a commit message"`
	Commit     string `json:"commit,omitempty" jsonschema:"the commit that holds it, when it is in a message, when the final state does not have it, or for a file version that is not searched or binary"`
	Size       int64  `json:"size,omitempty" jsonschema:"size in bytes of a binary file version"`
}

// ChangeHidden says what a change pushes without showing it.
type ChangeHidden struct {
	Count  int           `json:"count" jsonschema:"hidden parts in total; above 0 an approval needs acknowledge_hidden"`
	Places []HiddenPlace `json:"places" jsonschema:"where they are, the first 200"`
}

// Check is a CI check of a change.
type Check struct {
	Name  string `json:"name" jsonschema:"check name"`
	State string `json:"state" jsonschema:"pending, success, failure or neutral"`
	URL   string `json:"url,omitempty" jsonschema:"link to the check"`
}

// ReviewComment is a comment on a line of a change.
type ReviewComment struct {
	ID        string    `json:"id" jsonschema:"comment id"`
	Path      string    `json:"path" jsonschema:"file the comment is on"`
	Side      Side      `json:"side" jsonschema:"old or new side of the diff"`
	Line      int       `json:"line" jsonschema:"line number on that side"`
	Body      string    `json:"body" jsonschema:"the comment"`
	HeadSHA   string    `json:"head_sha" jsonschema:"the head the comment was made on"`
	Outdated  bool      `json:"outdated" jsonschema:"the head moved since"`
	Author    Actor     `json:"author" jsonschema:"who wrote it"`
	CreatedAt time.Time `json:"created_at" jsonschema:"when it was written"`
}

// ChangeKind says what a change is.
type ChangeKind string

// The change kinds.
const (
	ChangeKindPush  ChangeKind = "push"
	ChangeKindForge ChangeKind = "forge"
)

// Change is a set of commits an agent wants to push.
type Change struct {
	ID            string          `json:"id" jsonschema:"change id"`
	Kind          ChangeKind      `json:"kind" jsonschema:"push: a push held at the gate. forge: the content of a pull request or merge request that an agent wants to open or merge, which is never pushed; its approval has the call in forge"`
	Version       int             `json:"version" jsonschema:"counts the pushes to the same ref; each push is a change of its own with a new id, and the earlier one becomes superseded"`
	ApprovalID    string          `json:"approval_id" jsonschema:"the approval that decides it"`
	SessionID     string          `json:"session_id" jsonschema:"the session that made it"`
	RunID         string          `json:"run_id,omitempty" jsonschema:"the run of the session"`
	Repository    string          `json:"repository" jsonschema:"repository, e.g. owner/name"`
	Ref           string          `json:"ref" jsonschema:"the ref to push to"`
	TargetBranch  string          `json:"target_branch" jsonschema:"the branch it is meant to land on"`
	BaseSHA       string          `json:"base_sha" jsonschema:"the commit it builds on"`
	HeadSHA       string          `json:"head_sha" jsonschema:"the commit to push"`
	UpstreamSHA   string          `json:"upstream_sha" jsonschema:"the ref as the host has it now"`
	Force         bool            `json:"force" jsonschema:"the push rewrites the ref: the new head does not contain upstream_sha, the old head; approving pushes with a lease on exactly that old head"`
	Lost          ChangeLost      `json:"lost" jsonschema:"for a force push the commits the branch would lose; empty otherwise"`
	State         ChangeState     `json:"state" jsonschema:"where it is"`
	Title         string          `json:"title" jsonschema:"what it does"`
	Commits       []Commit        `json:"commits" jsonschema:"its commits, oldest first"`
	Files         []ChangeFile    `json:"files" jsonschema:"its files with stats"`
	Warnings      []ChangeWarning `json:"warnings" jsonschema:"what to look at before approving: CI files, hidden characters, text that looks like a secret, also in commits whose content is gone again; the most severe kind first, at most 20 of a kind"`
	WarningTotals []WarningTotal  `json:"warning_totals" jsonschema:"the number of warnings of each kind there is, the most severe kind first"`
	Hidden        ChangeHidden    `json:"hidden" jsonschema:"the parts of the pushed content that are replaced by a marker, because they look like secrets"`
	Checks        []Check         `json:"checks" jsonschema:"CI checks"`
	Comments      []ReviewComment `json:"comments" jsonschema:"review comments"`
	ViewedPaths   []string        `json:"viewed_paths" jsonschema:"files the caller marked viewed at this head"`
	Additions     int             `json:"additions" jsonschema:"lines added in total"`
	Deletions     int             `json:"deletions" jsonschema:"lines deleted in total"`
	CreatedAt     time.Time       `json:"created_at" jsonschema:"creation time"`
	PushedAt      *time.Time      `json:"pushed_at,omitempty" jsonschema:"when it was pushed"`
	PushError     string          `json:"push_error,omitempty" jsonschema:"why the push failed"`
}

// HunkLine is one line of a hunk.
type HunkLine struct {
	Kind    LineKind `json:"kind" jsonschema:"context, add or del"`
	OldLine int      `json:"old_line,omitempty" jsonschema:"line number on the old side"`
	NewLine int      `json:"new_line,omitempty" jsonschema:"line number on the new side"`
	Text    string   `json:"text" jsonschema:"the line without its leading marker"`
}

// Hunk is a contiguous part of a diff.
type Hunk struct {
	Header   string     `json:"header" jsonschema:"the @@ header"`
	OldStart int        `json:"old_start" jsonschema:"first line on the old side"`
	OldLines int        `json:"old_lines" jsonschema:"lines on the old side"`
	NewStart int        `json:"new_start" jsonschema:"first line on the new side"`
	NewLines int        `json:"new_lines" jsonschema:"lines on the new side"`
	Lines    []HunkLine `json:"lines" jsonschema:"the lines"`
}

// FileDiff is the structured diff of one file.
type FileDiff struct {
	File  ChangeFile `json:"file" jsonschema:"the file with its stats"`
	Hunks []Hunk     `json:"hunks" jsonschema:"the hunks, in order"`
}

// Blob is the full text of one side of a file.
type Blob struct {
	Path      string `json:"path" jsonschema:"path of the file"`
	Side      Side   `json:"side" jsonschema:"old or new"`
	Text      string `json:"text" jsonschema:"the whole file"`
	Binary    bool   `json:"binary" jsonschema:"the file is binary: no text"`
	Truncated bool   `json:"truncated" jsonschema:"the text was cut at the limit"`
}

// Patch is the whole unified diff of a change.
type Patch struct {
	Patch     string `json:"patch" jsonschema:"the unified diff"`
	Truncated bool   `json:"truncated" jsonschema:"the diff was cut at the limit"`
}

// ChangeListIn filters changes.
type ChangeListIn struct {
	ops.Page
	State      ChangeState `json:"state,omitempty" jsonschema:"only changes in this state"`
	Repository string      `json:"repository,omitempty" jsonschema:"only changes to this repository"`
	SessionID  string      `json:"session_id,omitempty" jsonschema:"only changes of this session"`
	ProjectID  string      `json:"project_id,omitempty" jsonschema:"only what belongs to this project; an agent is held to its own project"`
}

// ChangeIDIn addresses one change.
type ChangeIDIn struct {
	ID string `json:"id" jsonschema:"change id"`
}

// ChangeFileIn addresses one file of a change.
type ChangeFileIn struct {
	ID   string `json:"id" jsonschema:"change id"`
	Path string `json:"path" jsonschema:"path of the file in the new tree"`
}

// ChangeBlobIn addresses one side of a file.
type ChangeBlobIn struct {
	ID   string `json:"id" jsonschema:"change id"`
	Path string `json:"path" jsonschema:"path of the file"`
	Side Side   `json:"side" jsonschema:"old or new"`
}

// ChangeCommentAddIn adds a review comment.
type ChangeCommentAddIn struct {
	ID      string `json:"id" jsonschema:"change id"`
	Path    string `json:"path" jsonschema:"file to comment on"`
	Side    Side   `json:"side" jsonschema:"old or new side of the diff"`
	Line    int    `json:"line" jsonschema:"line number on that side"`
	Body    string `json:"body" jsonschema:"the comment"`
	HeadSHA string `json:"head_sha" jsonschema:"the head being reviewed; a moved head is a conflict"`
}

// ChangeCommentListIn lists review comments.
type ChangeCommentListIn struct {
	ops.Page
	ID   string `json:"id" jsonschema:"change id"`
	Path string `json:"path,omitempty" jsonschema:"only comments on this file"`
}

// ChangeCommentDeleteIn deletes a review comment.
type ChangeCommentDeleteIn struct {
	ID        string `json:"id" jsonschema:"change id"`
	CommentID string `json:"comment_id" jsonschema:"comment id"`
}

// ChangeViewedSetIn marks a file viewed or not, for the caller.
type ChangeViewedSetIn struct {
	ID      string `json:"id" jsonschema:"change id"`
	Path    string `json:"path" jsonschema:"file path"`
	HeadSHA string `json:"head_sha" jsonschema:"the head that was viewed; a new head resets the marks"`
	Viewed  bool   `json:"viewed" jsonschema:"true marks it viewed, false clears the mark"`
}

// Viewed is the files the caller has marked viewed.
type Viewed struct {
	ViewedPaths []string `json:"viewed_paths" jsonschema:"files marked viewed at this head"`
}

// ChangePatchIn reads the whole diff.
type ChangePatchIn struct {
	ID         string `json:"id" jsonschema:"change id"`
	Commit     string `json:"commit,omitempty" jsonschema:"only this commit of the change, with its whole message (a sha from commits)"`
	Range      bool   `json:"range,omitempty" jsonschema:"for a force push: the range diff from the old head to the new one (git range-diff) instead of the net diff"`
	LimitBytes int    `json:"limit_bytes,omitempty" jsonschema:"cut the diff at this many bytes (server default when absent)"`
}
