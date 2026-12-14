package db

import (
	"io"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thomiceli/opengist/internal/config"
)

// TestCommentPlacementScopes - the SQL of PlacedComments and UnplacedComments
// splits comments the way IsPlacedAt does, for each kind of anchor.
func TestCommentPlacementScopes(t *testing.T) {
	require.NoError(t, config.InitConfig("", io.Discard))
	config.C.OpengistHome = t.TempDir()
	require.NoError(t, Setup("opengist.db"))
	t.Cleanup(func() { _ = Close() })

	user := &User{Username: "thomas"}
	require.NoError(t, db.Create(user).Error)
	require.NoError(t, db.Exec("INSERT INTO gists (uuid, user_id) VALUES (?, ?)", "placement", user.ID).Error)
	gist := &Gist{}
	require.NoError(t, db.Where("uuid = ?", "placement").First(gist).Error)
	files := RevisionFiles{
		BlobHashes: map[string]string{"main.py": "aaa", "fit.ipynb": "nnn"},
		Cells:      map[string]map[string]string{"fit.ipynb": {"fit-1": "h2"}},
	}

	comment := func(content string, anchor *Anchor, blobHash string, cellHash string) *GistComment {
		comment := &GistComment{GistID: gist.ID, UserID: user.ID, Content: content}
		if anchor != nil {
			comment.SetAnchor(*anchor)
			comment.SetAnchoredCell(blobHash, cellHash, "x")
		}
		require.NoError(t, db.Create(comment).Error)
		return comment
	}
	cellLines := &Anchor{FileName: "fit.ipynb", CommitSha: "abc", CellID: "fit-1", LineStart: 1, LineEnd: 1}
	comments := []*GistComment{
		comment("FileLines", &Anchor{FileName: "main.py", CommitSha: "abc", LineStart: 1, LineEnd: 1}, "aaa", ""),
		comment("ChangedFileLines", &Anchor{FileName: "main.py", CommitSha: "abc", LineStart: 1, LineEnd: 1}, "old", ""),
		comment("Cell", &Anchor{FileName: "fit.ipynb", CommitSha: "abc", CellID: "fit-1"}, "old", "old"),
		comment("DeletedCell", &Anchor{FileName: "fit.ipynb", CommitSha: "abc", CellID: "gone"}, "nnn", "h2"),
		comment("UnchangedCellLines", cellLines, "old", "h2"),
		comment("ChangedCellLines", cellLines, "nnn", "old"),
		comment("WholeGist", nil, "", ""),
	}

	contents := func(scope CommentScope) []string {
		found, err := gist.GetComments(scope)
		require.NoError(t, err)
		var names []string
		for _, comment := range found {
			names = append(names, comment.Content)
		}
		return names
	}
	var placed, unplaced []string
	for _, comment := range comments {
		if comment.IsPlacedAt(files) {
			placed = append(placed, comment.Content)
		} else {
			unplaced = append(unplaced, comment.Content)
		}
	}
	require.Equal(t, []string{"FileLines", "Cell", "UnchangedCellLines"}, placed)
	require.ElementsMatch(t, placed, contents(PlacedComments(files)))
	require.ElementsMatch(t, unplaced, contents(UnplacedComments(files)))
}
