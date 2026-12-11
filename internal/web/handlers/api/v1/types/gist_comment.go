package types

import "time"

// GistComment is the shape returned by the gist comments endpoints. `body` is
// the raw Markdown content of the comment; `url` is its API URL and
// `html_url` its web permalink, which redirects to wherever it is shown.
// `path`, `commit_id`, `start_line` and `line` name the lines of a file the
// comment is attached to, and are null for a comment on the whole gist or a
// reply. `in_reply_to_id` is the comment a reply answers, and `resolved` is
// whether the thread a line comment roots is resolved.
type GistComment struct {
	ID          uint       `json:"id"`
	URL         string     `json:"url"`
	HTMLUrl     string     `json:"html_url"`
	Body        string     `json:"body"`
	Path        *string    `json:"path"`
	CommitID    *string    `json:"commit_id"`
	StartLine   *uint      `json:"start_line"`
	Line        *uint      `json:"line"`
	InReplyToID *uint      `json:"in_reply_to_id"`
	Resolved    bool       `json:"resolved"`
	User        SimpleUser `json:"user"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// GistCommentInput is the request body for POST and PATCH
// /gists/:uuid/comments: the Markdown content of the comment, on POST only the
// lines it is attached to or the comment it replies to, and on PATCH only
// whether its thread is resolved. `start_line` defaults to `line`.
type GistCommentInput struct {
	Body        *string `json:"body"`
	Path        string  `json:"path"`
	CommitID    string  `json:"commit_id"`
	StartLine   *uint   `json:"start_line"`
	Line        uint    `json:"line"`
	InReplyToID uint    `json:"in_reply_to_id"`
	Resolved    *bool   `json:"resolved"`
}
