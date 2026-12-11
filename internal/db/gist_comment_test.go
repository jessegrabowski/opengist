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
