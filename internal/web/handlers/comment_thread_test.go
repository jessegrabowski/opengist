package handlers_test

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thomiceli/opengist/internal/db"
	"github.com/thomiceli/opengist/internal/web/handlers"
	webtest "github.com/thomiceli/opengist/internal/web/test"
)

func TestAttachComment(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	s.Register(t, "thomas")
	_, gist, _, _ := s.CreateGist(t, "0")
	_, otherGist, _, _ := s.CreateGist(t, "0")

	create := func(gist *db.Gist, anchor *db.LineAnchor, parentID uint) *db.GistComment {
		comment := &db.GistComment{GistID: gist.ID, UserID: gist.UserID, Content: "comment"}
		require.NoError(t, handlers.AttachComment(gist, comment, anchor, parentID))
		require.NoError(t, comment.Create())
		return comment
	}
	lineOne := func(gist *db.Gist) *db.LineAnchor {
		sha, err := gist.ResolveRevision("HEAD")
		require.NoError(t, err)
		return &db.LineAnchor{FileName: "file.txt", CommitSha: sha, LineStart: 1, LineEnd: 1}
	}

	root := create(gist, lineOne(gist), 0)
	reply := create(gist, nil, root.ID)
	wholeGist := create(gist, nil, 0)
	otherRoot := create(otherGist, lineOne(otherGist), 0)

	require.Equal(t, root.ID, *reply.ParentID)
	require.Nil(t, reply.LineAnchor())
	require.Nil(t, wholeGist.ParentID)
	require.Nil(t, wholeGist.LineAnchor())

	for name, tc := range map[string]struct {
		anchor   *db.LineAnchor
		parentID uint
	}{
		"ToCommentOnWholeGist": {nil, wholeGist.ID},
		"ToReply":              {nil, reply.ID},
		"ToCommentOfOtherGist": {nil, otherRoot.ID},
		"ToUnknownComment":     {nil, otherRoot.ID + 100},
		"WithLines":            {lineOne(gist), root.ID},
	} {
		t.Run(name, func(t *testing.T) {
			comment := &db.GistComment{}
			require.ErrorIs(t, handlers.AttachComment(gist, comment, tc.anchor, tc.parentID), handlers.ErrInvalidReply)
			require.Nil(t, comment.ParentID)
			require.Nil(t, comment.LineAnchor())
		})
	}

	t.Run("ThreadDeletedBeforeTheReplyIsInserted", func(t *testing.T) {
		doomed := create(gist, lineOne(gist), 0)
		late := &db.GistComment{GistID: gist.ID, UserID: gist.UserID, Content: "too late"}
		require.NoError(t, handlers.AttachComment(gist, late, nil, doomed.ID))
		require.NoError(t, doomed.Delete())

		require.ErrorIs(t, late.Create(), db.ErrThreadGone)
		count, err := gist.CountComments(db.AllComments)
		require.NoError(t, err)
		refreshed, err := db.GetGistByID(strconv.FormatUint(uint64(gist.ID), 10))
		require.NoError(t, err)
		require.Equal(t, int64(refreshed.NbComments), count)
	})
}
