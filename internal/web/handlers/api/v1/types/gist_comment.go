package types

import "time"

// GistComment is the shape returned by the gist comments endpoints. `body` is
// the raw Markdown content of the comment; `url` is its API URL and
// `html_url` its web permalink, which redirects to wherever it is shown.
// `path`, `commit_id`, `start_line` and `line` name the lines of a file the
// comment is attached to, and are null for a comment on the whole gist.
type GistComment struct {
	ID        uint       `json:"id"`
	URL       string     `json:"url"`
	HTMLUrl   string     `json:"html_url"`
	Body      string     `json:"body"`
	Path      *string    `json:"path"`
	CommitID  *string    `json:"commit_id"`
	StartLine *uint      `json:"start_line"`
	Line      *uint      `json:"line"`
	User      SimpleUser `json:"user"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// GistCommentInput is the request body for POST and PATCH
// /gists/:uuid/comments: the Markdown content of the comment and, on POST
// only, the lines it is attached to. `start_line` defaults to `line`.
type GistCommentInput struct {
	Body      string `json:"body"`
	Path      string `json:"path"`
	CommitID  string `json:"commit_id"`
	StartLine *uint  `json:"start_line"`
	Line      uint   `json:"line"`
}
