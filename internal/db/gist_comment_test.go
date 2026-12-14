package db_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thomiceli/opengist/internal/db"
)

func TestGistCommentLineAnchorNeedsEveryColumn(t *testing.T) {
	comment := &db.GistComment{}
	comment.SetAnchor(db.Anchor{FileName: "main.py", CommitSha: "abc1234def", LineStart: 2, LineEnd: 3})
	require.Equal(t, &db.Anchor{FileName: "main.py", CommitSha: "abc1234def", LineStart: 2, LineEnd: 3}, comment.Anchor())

	comment.LineEnd = nil
	require.Nil(t, comment.Anchor())
}

func TestGistCommentCellAnchor(t *testing.T) {
	comment := &db.GistComment{}
	comment.SetAnchor(db.Anchor{FileName: "main.py", CommitSha: "abc1234def", LineStart: 2, LineEnd: 3})
	comment.SetAnchor(db.Anchor{FileName: "fit.ipynb", CommitSha: "abc1234def", CellID: "fit-1"})
	require.Equal(t, &db.Anchor{FileName: "fit.ipynb", CommitSha: "abc1234def", CellID: "fit-1"}, comment.Anchor())
	require.Nil(t, comment.LineStart)

	onLines := db.Anchor{FileName: "fit.ipynb", CommitSha: "abc1234def", CellID: "fit-1", LineStart: 2, LineEnd: 3}
	comment.SetAnchor(onLines)
	require.Equal(t, &onLines, comment.Anchor())

	// a row with half a range of lines is no anchor
	comment.LineEnd = nil
	require.Nil(t, comment.Anchor())
}

func TestGistCommentIsPlacedAt(t *testing.T) {
	files := db.RevisionFiles{
		BlobHashes: map[string]string{"main.py": "aaa", "other.py": "bbb", "fit.ipynb": "nnn", "copy.ipynb": "ccc"},
		Cells:      map[string]map[string]string{"fit.ipynb": {"intro": "h1", "fit-1": "h2"}, "copy.ipynb": {"other": "h3"}},
	}
	anchored := func(fileName string, blobHash string) *db.GistComment {
		comment := &db.GistComment{}
		comment.SetAnchor(db.Anchor{FileName: fileName, CommitSha: "abc1234def", LineStart: 1, LineEnd: 1})
		comment.SetAnchoredCode(blobHash, "a = 1")
		return comment
	}
	withoutBlobHash := anchored("main.py", "aaa")
	withoutBlobHash.BlobHash = nil
	onCell := func(fileName string, cellID string) *db.GistComment {
		comment := &db.GistComment{}
		comment.SetAnchor(db.Anchor{FileName: fileName, CommitSha: "abc1234def", CellID: cellID})
		comment.SetAnchoredCell("old", "old", "a = 1")
		return comment
	}
	onCellLines := func(cellHash string) *db.GistComment {
		comment := &db.GistComment{}
		comment.SetAnchor(db.Anchor{FileName: "fit.ipynb", CommitSha: "abc1234def", CellID: "fit-1", LineStart: 1, LineEnd: 1})
		comment.SetAnchoredCell("old", cellHash, "a = 1")
		return comment
	}

	for name, tc := range map[string]struct {
		comment *db.GistComment
		placed  bool
	}{
		"SameBlob":              {anchored("main.py", "aaa"), true},
		"ChangedBlob":           {anchored("main.py", "ccc"), false},
		"OtherFilesBlob":        {anchored("main.py", "bbb"), false},
		"RemovedFile":           {anchored("gone.py", "aaa"), false},
		"WithoutBlobHash":       {withoutBlobHash, false},
		"OnCell":                {onCell("fit.ipynb", "fit-1"), true},
		"OnDeletedCell":         {onCell("fit.ipynb", "gone"), false},
		"OnOtherNotebook":       {onCell("copy.ipynb", "fit-1"), false},
		"OnUnchangedCellsLines": {onCellLines("h2"), true},
		"OnChangedCellsLines":   {onCellLines("h9"), false},
		"Unanchored":            {&db.GistComment{}, false},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.placed, tc.comment.IsPlacedAt(files))
		})
	}
}
