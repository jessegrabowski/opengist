package db_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thomiceli/opengist/internal/db"
)

func TestGistCommentLineAnchorNeedsEveryColumn(t *testing.T) {
	comment := &db.GistComment{}
	comment.SetLineAnchor(db.LineAnchor{FileName: "main.py", CommitSha: "abc1234def", LineStart: 2, LineEnd: 3})
	require.Equal(t, &db.LineAnchor{FileName: "main.py", CommitSha: "abc1234def", LineStart: 2, LineEnd: 3}, comment.LineAnchor())

	comment.LineEnd = nil
	require.Nil(t, comment.LineAnchor())
}

func TestGistCommentIsPlacedAt(t *testing.T) {
	blobHashes := map[string]string{"main.py": "aaa", "other.py": "bbb"}
	anchored := func(fileName string, blobHash string) *db.GistComment {
		comment := &db.GistComment{}
		comment.SetLineAnchor(db.LineAnchor{FileName: fileName, CommitSha: "abc1234def", LineStart: 1, LineEnd: 1})
		comment.SetAnchoredCode(blobHash, "a = 1")
		return comment
	}
	withoutBlobHash := anchored("main.py", "aaa")
	withoutBlobHash.BlobHash = nil

	for name, tc := range map[string]struct {
		comment *db.GistComment
		placed  bool
	}{
		"SameBlob":        {anchored("main.py", "aaa"), true},
		"ChangedBlob":     {anchored("main.py", "ccc"), false},
		"OtherFilesBlob":  {anchored("main.py", "bbb"), false},
		"RemovedFile":     {anchored("gone.py", "aaa"), false},
		"WithoutBlobHash": {withoutBlobHash, false},
		"Unanchored":      {&db.GistComment{}, false},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.placed, tc.comment.IsPlacedAt(blobHashes))
		})
	}
}
