package handlers_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thomiceli/opengist/internal/db"
	"github.com/thomiceli/opengist/internal/git"
	"github.com/thomiceli/opengist/internal/web/handlers"
	webtest "github.com/thomiceli/opengist/internal/web/test"
)

func TestValidateLineAnchor(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	// 100000 lines of 8 bytes, past the 512 KiB the gist page shows of a file.
	// big.txt must sort before notebook.ipynb, because git.CatFileBatch stops
	// truncating every file listed after a notebook.
	bigFile := strings.Repeat("line ok\n", 100000)

	s.Register(t, "thomas")
	s.Login(t, "thomas")
	resp := s.Request(t, "POST", "/", url.Values{
		"title":   {"Test"},
		"name":    {"main.py", "notes.md", "notebook.ipynb", "data.csv", "big.txt"},
		"content": {"a = 1\nb = 2\nc = 3", "# Notes", "{}", "a,b\n1,2", bigFile},
		"private": {"0"},
	}, 302)
	location := strings.Split(strings.TrimPrefix(resp.Header.Get("Location"), "/"), "/")
	gist, err := db.GetGist(location[0], location[1])
	require.NoError(t, err)
	sha, err := gist.ResolveRevision("HEAD")
	require.NoError(t, err)
	dangling := git.DanglingCommit(t, gist.User.Username, gist.Uuid)

	anchor := func(fileName, commitSha string, lineStart, lineEnd uint) *db.LineAnchor {
		return &db.LineAnchor{FileName: fileName, CommitSha: commitSha, LineStart: lineStart, LineEnd: lineEnd}
	}

	for name, valid := range map[string]*db.LineAnchor{
		"OneLine":      anchor("main.py", sha, 2, 2),
		"WholeFile":    anchor("main.py", sha, 1, 3),
		"BigFileStart": anchor("big.txt", sha, 1, 1),
	} {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, handlers.ValidateLineAnchor(gist, valid))
		})
	}

	for name, invalid := range map[string]*db.LineAnchor{
		"NoFileName":          anchor("", sha, 1, 1),
		"NoCommit":            anchor("main.py", "", 1, 1),
		"ShortSha":            anchor("main.py", sha[:7], 1, 1),
		"SymbolicRef":         anchor("main.py", "HEAD", 1, 1),
		"UnknownCommit":       anchor("main.py", strings.Repeat("0", 40), 1, 1),
		"CommitNotInHistory":  anchor("main.py", dangling, 1, 1),
		"UnknownFile":         anchor("other.py", sha, 1, 1),
		"PercentEncodedName":  anchor("main%2Epy", sha, 1, 1),
		"EncodedMarkdownName": anchor("notes%2Emd", sha, 1, 1),
		"LineZero":            anchor("main.py", sha, 0, 1),
		"EndBeforeStart":      anchor("main.py", sha, 3, 2),
		"PastLastLine":        anchor("main.py", sha, 3, 4),
		"PastTruncation":      anchor("big.txt", sha, 99999, 99999),
		"MarkdownFile":        anchor("notes.md", sha, 1, 1),
		"NotebookFile":        anchor("notebook.ipynb", sha, 1, 1),
		"CsvFile":             anchor("data.csv", sha, 1, 1),
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, handlers.ValidateLineAnchor(gist, invalid), handlers.ErrInvalidLineAnchor)
		})
	}
}
