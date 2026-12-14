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

func TestAttachLineAnchor(t *testing.T) {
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
		"name":    {"main.py", "notes.md", "notebook.ipynb", "data.csv", "big.txt", "cr.txt", "mixed.txt", "latin1.txt", "wide.txt"},
		"content": {"a = 1\nb = 2\nc = 3", "# Notes", "{}", "a,b\n1,2", bigFile, "a\rb\rc", "a\rb\r\nc\nd", "caf\xe9 = 1", strings.Repeat("中", 2000)},
		"private": {"0"},
	}, 302)
	location := strings.Split(strings.TrimPrefix(resp.Header.Get("Location"), "/"), "/")
	gist, err := db.GetGist(location[0], location[1])
	require.NoError(t, err)
	sha, err := gist.ResolveRevision("HEAD")
	require.NoError(t, err)
	dangling := git.DanglingCommit(t, gist.User.Username, gist.Uuid)

	anchor := func(fileName, commitSha string, lineStart, lineEnd uint) *db.Anchor {
		return &db.Anchor{FileName: fileName, CommitSha: commitSha, LineStart: lineStart, LineEnd: lineEnd}
	}

	files, _, err := gist.Files(sha, false)
	require.NoError(t, err)
	blobHashes := map[string]string{}
	for _, file := range files {
		blobHashes[file.Filename] = file.Hash
	}

	for name, tc := range map[string]struct {
		anchor  *db.Anchor
		excerpt string
	}{
		"OneLine":      {anchor("main.py", sha, 2, 2), "b = 2"},
		"WholeFile":    {anchor("main.py", sha, 1, 3), "a = 1\nb = 2\nc = 3"},
		"BigFileStart": {anchor("big.txt", sha, 1, 1), "line ok"},
		// the page numbers the lines of a file after turning "\r\n" and "\r" into "\n"
		"CarriageReturns":       {anchor("cr.txt", sha, 3, 3), "c"},
		"MixedLineBreaks":       {anchor("mixed.txt", sha, 2, 4), "b\nc\nd"},
		"InvalidUtf8IsReplaced": {anchor("latin1.txt", sha, 1, 1), "caf\uFFFD = 1"},
	} {
		t.Run(name, func(t *testing.T) {
			comment := &db.GistComment{}
			require.NoError(t, handlers.AttachAnchor(gist, comment, tc.anchor))
			require.Equal(t, tc.anchor, comment.Anchor())
			require.Equal(t, blobHashes[tc.anchor.FileName], *comment.BlobHash)
			require.Equal(t, tc.excerpt, *comment.Excerpt)
		})
	}

	t.Run("LongExcerptIsCut", func(t *testing.T) {
		comment := &db.GistComment{}
		require.NoError(t, handlers.AttachAnchor(gist, comment, anchor("big.txt", sha, 1, 1000)))
		require.Len(t, *comment.Excerpt, 4096)
		require.True(t, strings.HasPrefix(bigFile, *comment.Excerpt))
	})

	t.Run("LongExcerptIsCutBetweenCharacters", func(t *testing.T) {
		comment := &db.GistComment{}
		require.NoError(t, handlers.AttachAnchor(gist, comment, anchor("wide.txt", sha, 1, 1)))
		// 4096 bytes would end inside the 1366th three-byte character
		require.Equal(t, strings.Repeat("中", 1365), *comment.Excerpt)
	})

	for name, invalid := range map[string]*db.Anchor{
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
			comment := &db.GistComment{}
			require.ErrorIs(t, handlers.AttachAnchor(gist, comment, invalid), handlers.ErrInvalidLineAnchor)
			require.Nil(t, comment.Anchor())
		})
	}
}

func TestAttachCellAnchor(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	notebook := `{"cells": [
		{"id": "intro", "cell_type": "markdown", "source": "# Fit"},
		{"id": "fit-1", "cell_type": "code", "source": ["model = fit()\n", "model.summary()"]},
		{"cell_type": "code", "source": "no id"}
	], "metadata": {}, "nbformat": 4, "nbformat_minor": 5}`
	// past the 512 KiB the gist page shows of other files, which a notebook,
	// whatever the case of its extension, is read whole past
	bigNotebook := `{"cells": [{"id": "big", "cell_type": "code", "source": "x"}], "metadata": {"pad": "` + strings.Repeat("x", 600000) + `"}}`
	s.Register(t, "thomas")
	s.Login(t, "thomas")
	resp := s.Request(t, "POST", "/", url.Values{
		"title":   {"Test"},
		"name":    {"analysis.ipynb", "broken.ipynb", "main.py", "BIG.IPYNB"},
		"content": {notebook, `{"cells": [`, "a = 1", bigNotebook},
		"private": {"0"},
	}, 302)
	location := strings.Split(strings.TrimPrefix(resp.Header.Get("Location"), "/"), "/")
	gist, err := db.GetGist(location[0], location[1])
	require.NoError(t, err)
	sha, err := gist.ResolveRevision("HEAD")
	require.NoError(t, err)
	dangling := git.DanglingCommit(t, gist.User.Username, gist.Uuid)

	cell := func(fileName, commitSha, cellID string) *db.Anchor {
		return &db.Anchor{FileName: fileName, CommitSha: commitSha, CellID: cellID}
	}
	cellLines := func(cellID string, lineStart, lineEnd uint) *db.Anchor {
		return &db.Anchor{FileName: "analysis.ipynb", CommitSha: sha, CellID: cellID, LineStart: lineStart, LineEnd: lineEnd}
	}

	t.Run("CellOfNotebook", func(t *testing.T) {
		comment := &db.GistComment{}
		require.NoError(t, handlers.AttachAnchor(gist, comment, cell("analysis.ipynb", sha, "fit-1")))
		require.Equal(t, cell("analysis.ipynb", sha, "fit-1"), comment.Anchor())
		require.Nil(t, comment.LineStart)
		require.NotEmpty(t, *comment.BlobHash)
		require.Equal(t, "model = fit()\nmodel.summary()", *comment.Excerpt)
		require.NotEmpty(t, *comment.CellHash)
	})

	t.Run("LinesOfCodeCell", func(t *testing.T) {
		comment := &db.GistComment{}
		require.NoError(t, handlers.AttachAnchor(gist, comment, cellLines("fit-1", 2, 2)))
		require.Equal(t, cellLines("fit-1", 2, 2), comment.Anchor())
		require.Equal(t, "model.summary()", *comment.Excerpt)

		onCell := &db.GistComment{}
		require.NoError(t, handlers.AttachAnchor(gist, onCell, cell("analysis.ipynb", sha, "fit-1")))
		require.Equal(t, *onCell.CellHash, *comment.CellHash)
	})

	t.Run("CellOfBigNotebookWithUpperCaseExtension", func(t *testing.T) {
		comment := &db.GistComment{}
		require.NoError(t, handlers.AttachAnchor(gist, comment, cell("BIG.IPYNB", sha, "big")))
	})

	for name, invalid := range map[string]*db.Anchor{
		"UnknownCell":         cell("analysis.ipynb", sha, "gone"),
		"MalformedID":         cell("analysis.ipynb", sha, "fit 1"),
		"NotANotebook":        cell("main.py", sha, "fit-1"),
		"UnparsableNotebook":  cell("broken.ipynb", sha, "fit-1"),
		"UnknownFile":         cell("other.ipynb", sha, "fit-1"),
		"CommitNotInHistory":  cell("analysis.ipynb", dangling, "fit-1"),
		"LinesOfMarkdownCell": cellLines("intro", 1, 1),
		"LinesPastCell":       cellLines("fit-1", 2, 3),
		"ReversedLines":       cellLines("fit-1", 2, 1),
		"HalfARange":          cellLines("fit-1", 0, 1),
	} {
		t.Run(name, func(t *testing.T) {
			comment := &db.GistComment{}
			require.ErrorIs(t, handlers.AttachAnchor(gist, comment, invalid), handlers.ErrInvalidCellAnchor)
			require.Nil(t, comment.Anchor())
		})
	}
}
