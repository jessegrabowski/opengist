package v1_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thomiceli/opengist/internal/config"
	"github.com/thomiceli/opengist/internal/db"
	"github.com/thomiceli/opengist/internal/web/handlers/api/v1/types"
	webtest "github.com/thomiceli/opengist/internal/web/test"
)

// postCommentAPI posts body as a comment on the gist uuid and returns the
// created comment.
func postCommentAPI(t *testing.T, s *webtest.Server, tok, uuid, body string) types.GistComment {
	var c types.GistComment
	s.APIRequestUnmarshal(t, "POST", "/api/gists/"+uuid+"/comments", tok, map[string]string{"body": body}, &c, 201)
	return c
}

func commentURI(uuid string, id uint) string {
	return "/api/gists/" + uuid + "/comments/" + strconv.FormatUint(uint64(id), 10)
}

func TestListComments_VisibilityAccess(t *testing.T) {
	s := setupGetGist(t)

	_, gPub, _, _ := s.CreateGistAs(t, "owner", "0")
	_, gUnl, _, _ := s.CreateGistAs(t, "owner", "1")
	_, gPriv, _, _ := s.CreateGistAs(t, "owner", "2")

	ownerTok := apiTokenFor(t, s, "owner", db.ReadPermission)
	ownerNoScope := apiTokenFor(t, s, "owner", db.NoPermission)
	otherTok := apiTokenFor(t, s, "other", db.ReadPermission)

	cases := []struct {
		name string
		uuid string
		tok  string
		want int
	}{
		{"public/anonymous", gPub.Uuid, "", 200},
		{"public/scoped other", gPub.Uuid, otherTok, 200},
		{"unlisted/anonymous", gUnl.Uuid, "", 200},
		{"unlisted/scoped other", gUnl.Uuid, otherTok, 200},
		{"private/anonymous", gPriv.Uuid, "", 404},
		{"private/no-scope owner", gPriv.Uuid, ownerNoScope, 404},
		{"private/scoped other", gPriv.Uuid, otherTok, 404},
		{"private/scoped owner", gPriv.Uuid, ownerTok, 200},
		{"unknown gist", "does-not-exist", ownerTok, 404},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s.APIRequest(t, "GET", "/api/gists/"+c.uuid+"/comments", c.tok, nil, c.want)
		})
	}
}

func TestCreateComment_API(t *testing.T) {
	s := setupGetGist(t)

	_, g, _, ident := s.CreateGistAs(t, "owner", "0")
	otherWrite := apiTokenFor(t, s, "other", db.ReadWritePermission)
	otherRead := apiTokenFor(t, s, "other", db.ReadPermission)

	t.Run("Created", func(t *testing.T) {
		w, raw := s.APIRequest(t, "POST", "/api/gists/"+g.Uuid+"/comments", otherWrite, map[string]string{"body": "Nice *gist*\r\n"}, 201)
		var c types.GistComment
		require.NoError(t, json.Unmarshal(raw, &c))

		require.NotZero(t, c.ID)
		require.Equal(t, "Nice *gist*", c.Body)
		require.Equal(t, "other", c.User.Username)
		require.True(t, strings.HasSuffix(c.URL, commentURI(g.Uuid, c.ID)), c.URL)
		require.True(t, strings.HasSuffix(c.HTMLUrl, "/owner/"+ident+"/comments/"+strconv.FormatUint(uint64(c.ID), 10)), c.HTMLUrl)
		require.Equal(t, c.CreatedAt, c.UpdatedAt)
		require.Equal(t, c.URL, w.Header().Get("Location"))

		var got types.Gist
		s.APIRequestUnmarshal(t, "GET", "/api/gists/"+g.Uuid, "", nil, &got, 200)
		require.Equal(t, 1, got.CommentCount)
	})

	t.Run("Anonymous", func(t *testing.T) {
		s.APIRequest(t, "POST", "/api/gists/"+g.Uuid+"/comments", "", map[string]string{"body": "hi"}, 401)
	})

	t.Run("ReadOnlyToken", func(t *testing.T) {
		s.APIRequest(t, "POST", "/api/gists/"+g.Uuid+"/comments", otherRead, map[string]string{"body": "hi"}, 403)
	})

	t.Run("InvalidBody", func(t *testing.T) {
		for name, body := range map[string]interface{}{
			"missing":    map[string]string{},
			"empty":      map[string]string{"body": ""},
			"whitespace": map[string]string{"body": " \n\t "},
			"too long":   map[string]string{"body": strings.Repeat("a", 3001)},
			"not json":   "{",
		} {
			t.Run(name, func(t *testing.T) {
				s.APIRequest(t, "POST", "/api/gists/"+g.Uuid+"/comments", otherWrite, body, 422)
			})
		}
	})

	t.Run("Anchor", func(t *testing.T) {
		ownerWrite := apiTokenFor(t, s, "owner", db.ReadWritePermission)
		var lines types.Gist
		s.APIRequestUnmarshal(t, "POST", "/api/gists", ownerWrite, map[string]interface{}{
			"title":      "Lines",
			"visibility": "public",
			"files":      fileMap{"main.py": {"content": "a = 1\nb = 2\nc = 3"}, "notes.md": {"content": "# Notes"}},
		}, &lines, 201)
		sha := lines.Commits[0].Version
		uri := "/api/gists/" + lines.ID + "/comments"

		t.Run("Range", func(t *testing.T) {
			var c types.GistComment
			s.APIRequestUnmarshal(t, "POST", uri, otherWrite, map[string]interface{}{
				"body": "On these lines", "path": "main.py", "commit_id": sha, "start_line": 2, "line": 3,
			}, &c, 201)
			require.Equal(t, "main.py", *c.Path)
			require.Equal(t, sha, *c.CommitID)
			require.Equal(t, uint(2), *c.StartLine)
			require.Equal(t, uint(3), *c.Line)

			var got types.GistComment
			s.APIRequestUnmarshal(t, "GET", commentURI(lines.ID, c.ID), "", nil, &got, 200)
			require.Equal(t, c, got)
		})

		t.Run("StartLineDefaultsToLine", func(t *testing.T) {
			var c types.GistComment
			s.APIRequestUnmarshal(t, "POST", uri, otherWrite, map[string]interface{}{
				"body": "On this line", "path": "main.py", "commit_id": sha, "line": 1,
			}, &c, 201)
			require.Equal(t, uint(1), *c.StartLine)
			require.Equal(t, uint(1), *c.Line)
		})

		t.Run("Invalid", func(t *testing.T) {
			var before types.Gist
			s.APIRequestUnmarshal(t, "GET", "/api/gists/"+lines.ID, "", nil, &before, 200)

			for name, body := range map[string]map[string]interface{}{
				"PastLastLine":   {"body": "hi", "path": "main.py", "commit_id": sha, "line": 4},
				"ShortSha":       {"body": "hi", "path": "main.py", "commit_id": sha[:7], "line": 1},
				"UnknownFile":    {"body": "hi", "path": "other.py", "commit_id": sha, "line": 1},
				"MarkdownFile":   {"body": "hi", "path": "notes.md", "commit_id": sha, "line": 1},
				"PathOnly":       {"body": "hi", "path": "main.py"},
				"StartLineOnly":  {"body": "hi", "path": "main.py", "commit_id": sha, "start_line": 1},
				"EndBeforeStart": {"body": "hi", "path": "main.py", "commit_id": sha, "start_line": 3, "line": 2},
				"NegativeLine":   {"body": "hi", "path": "main.py", "commit_id": sha, "line": -1},
				"StartLineZero":  {"body": "hi", "path": "main.py", "commit_id": sha, "start_line": 0, "line": 2},
				"SymbolicRef":    {"body": "hi", "path": "main.py", "commit_id": "HEAD", "line": 1},
				"LineOnly":       {"body": "hi", "line": 1},
				"CommitOnly":     {"body": "hi", "commit_id": sha},
			} {
				t.Run(name, func(t *testing.T) {
					s.APIRequest(t, "POST", uri, otherWrite, body, 422)
				})
			}

			var after types.Gist
			s.APIRequestUnmarshal(t, "GET", "/api/gists/"+lines.ID, "", nil, &after, 200)
			require.Equal(t, before.CommentCount, after.CommentCount)
		})

		t.Run("EarlierCommit", func(t *testing.T) {
			var edited types.Gist
			s.APIRequestUnmarshal(t, "PATCH", "/api/gists/"+lines.ID, ownerWrite, map[string]interface{}{
				"files": fileMap{"main.py": {"content": "a = 1"}},
			}, &edited, 200)
			newSha := edited.Commits[0].Version
			require.NotEqual(t, sha, newSha)

			s.APIRequest(t, "POST", uri, otherWrite, map[string]interface{}{
				"body": "Gone at HEAD", "path": "main.py", "commit_id": sha, "line": 3,
			}, 201)
			s.APIRequest(t, "POST", uri, otherWrite, map[string]interface{}{
				"body": "Gone at HEAD", "path": "main.py", "commit_id": newSha, "line": 3,
			}, 422)
		})
	})

	t.Run("PrivateGist", func(t *testing.T) {
		_, gPriv, _, _ := s.CreateGistAs(t, "owner", "2")
		s.APIRequest(t, "POST", "/api/gists/"+gPriv.Uuid+"/comments", otherWrite, map[string]string{"body": "hi"}, 404)

		ownerWrite := apiTokenFor(t, s, "owner", db.ReadWritePermission)
		postCommentAPI(t, s, ownerWrite, gPriv.Uuid, "note to self")
	})

	t.Run("ArchivedGist", func(t *testing.T) {
		_, gArch, _, _ := s.CreateGistAs(t, "owner", "0")
		require.NoError(t, gArch.SetArchived(true))
		s.APIRequest(t, "POST", "/api/gists/"+gArch.Uuid+"/comments", otherWrite, map[string]string{"body": "hi"}, 403)
	})
}

func TestListAndGetComments_API(t *testing.T) {
	s := setupGetGist(t)

	_, g, _, _ := s.CreateGistAs(t, "owner", "0")
	_, gOther, _, _ := s.CreateGistAs(t, "owner", "0")
	ownerWrite := apiTokenFor(t, s, "owner", db.ReadWritePermission)
	otherWrite := apiTokenFor(t, s, "other", db.ReadWritePermission)

	first := postCommentAPI(t, s, otherWrite, g.Uuid, "first")
	second := postCommentAPI(t, s, ownerWrite, g.Uuid, "second")
	third := postCommentAPI(t, s, otherWrite, g.Uuid, "third")
	elsewhere := postCommentAPI(t, s, otherWrite, gOther.Uuid, "on another gist")

	t.Run("List", func(t *testing.T) {
		var list []types.GistComment
		w, raw := s.APIRequest(t, "GET", "/api/gists/"+g.Uuid+"/comments", "", nil, 200)
		require.NoError(t, json.Unmarshal(raw, &list))
		require.Len(t, list, 3)
		require.Equal(t, []uint{first.ID, second.ID, third.ID}, []uint{list[0].ID, list[1].ID, list[2].ID})
		require.Equal(t, "owner", list[1].User.Username)
		require.Equal(t, "3", w.Header().Get("X-Total"))
		require.Empty(t, w.Header().Get("Link"))
	})

	t.Run("ListIncludesLineComments", func(t *testing.T) {
		_, gLines, _, _ := s.CreateGistAs(t, "owner", "0")
		sha, err := gLines.ResolveRevision("HEAD")
		require.NoError(t, err)
		owner, err := db.GetUserByUsername("owner")
		require.NoError(t, err)

		general := postCommentAPI(t, s, otherWrite, gLines.Uuid, "on the gist")
		lineComment := &db.GistComment{GistID: gLines.ID, UserID: owner.ID, Content: "on a line"}
		lineComment.SetAnchor(db.Anchor{FileName: "file.txt", CommitSha: sha, LineStart: 1, LineEnd: 1})
		require.NoError(t, lineComment.Create())

		var list []types.GistComment
		w, raw := s.APIRequest(t, "GET", "/api/gists/"+gLines.Uuid+"/comments", "", nil, 200)
		require.NoError(t, json.Unmarshal(raw, &list))
		require.Len(t, list, 2)
		require.Equal(t, []uint{general.ID, lineComment.ID}, []uint{list[0].ID, list[1].ID})
		require.Nil(t, list[0].Path)
		require.Equal(t, "file.txt", *list[1].Path)
		require.Equal(t, sha, *list[1].CommitID)
		require.Equal(t, uint(1), *list[1].StartLine)
		require.Equal(t, uint(1), *list[1].Line)
		require.Equal(t, "2", w.Header().Get("X-Total"))
	})

	t.Run("Paginated", func(t *testing.T) {
		var list []types.GistComment
		w, raw := s.APIRequest(t, "GET", "/api/gists/"+g.Uuid+"/comments?per_page=2&page=2", "", nil, 200)
		require.NoError(t, json.Unmarshal(raw, &list))
		require.Len(t, list, 1)
		require.Equal(t, third.ID, list[0].ID)
		require.Equal(t, "2", w.Header().Get("X-Total-Pages"))
		require.Contains(t, w.Header().Get("Link"), `rel="prev"`)
		require.NotContains(t, w.Header().Get("Link"), `rel="next"`)
	})

	t.Run("Get", func(t *testing.T) {
		var c types.GistComment
		s.APIRequestUnmarshal(t, "GET", commentURI(g.Uuid, second.ID), "", nil, &c, 200)
		require.Equal(t, second, c)
	})

	t.Run("GetNotFound", func(t *testing.T) {
		s.APIRequest(t, "GET", commentURI(g.Uuid, elsewhere.ID), "", nil, 404)
		s.APIRequest(t, "GET", commentURI(g.Uuid, 999999), "", nil, 404)
		s.APIRequest(t, "GET", "/api/gists/"+g.Uuid+"/comments/abc", "", nil, 404)
	})
}

func TestUpdateComment_API(t *testing.T) {
	s := setupGetGist(t)

	_, g, _, _ := s.CreateGistAs(t, "owner", "0")
	ownerWrite := apiTokenFor(t, s, "owner", db.ReadWritePermission)
	otherWrite := apiTokenFor(t, s, "other", db.ReadWritePermission)
	adminWrite := apiTokenFor(t, s, "admin", db.ReadWritePermission)

	c := postCommentAPI(t, s, otherWrite, g.Uuid, "first version")

	t.Run("NotAuthor", func(t *testing.T) {
		// neither the gist owner nor an admin can rewrite someone's comment
		s.APIRequest(t, "PATCH", commentURI(g.Uuid, c.ID), ownerWrite, map[string]string{"body": "hacked"}, 403)
		s.APIRequest(t, "PATCH", commentURI(g.Uuid, c.ID), adminWrite, map[string]string{"body": "hacked"}, 403)
		s.APIRequest(t, "PATCH", commentURI(g.Uuid, c.ID), "", map[string]string{"body": "hacked"}, 401)
	})

	t.Run("InvalidBody", func(t *testing.T) {
		s.APIRequest(t, "PATCH", commentURI(g.Uuid, c.ID), otherWrite, map[string]string{"body": "  "}, 422)
	})

	t.Run("Author", func(t *testing.T) {
		var updated types.GistComment
		s.APIRequestUnmarshal(t, "PATCH", commentURI(g.Uuid, c.ID), otherWrite, map[string]string{"body": "second version"}, &updated, 200)
		require.Equal(t, c.ID, updated.ID)
		require.Equal(t, "second version", updated.Body)
		require.Equal(t, "other", updated.User.Username)

		var got types.GistComment
		s.APIRequestUnmarshal(t, "GET", commentURI(g.Uuid, c.ID), "", nil, &got, 200)
		require.Equal(t, "second version", got.Body)
	})

	t.Run("LinesCannotChange", func(t *testing.T) {
		sha, err := g.ResolveRevision("HEAD")
		require.NoError(t, err)
		var anchored types.GistComment
		s.APIRequestUnmarshal(t, "POST", "/api/gists/"+g.Uuid+"/comments", otherWrite, map[string]interface{}{
			"body": "on file.txt", "path": "file.txt", "commit_id": sha, "line": 1,
		}, &anchored, 201)
		before, err := db.GetGistComment(g.ID, anchored.ID)
		require.NoError(t, err)

		var updated types.GistComment
		s.APIRequestUnmarshal(t, "PATCH", commentURI(g.Uuid, anchored.ID), otherWrite, map[string]interface{}{
			"body": "on otherfile.txt now?", "path": "otherfile.txt", "commit_id": sha, "line": 1,
		}, &updated, 200)
		require.Equal(t, "on otherfile.txt now?", updated.Body)
		require.Equal(t, "file.txt", *updated.Path)

		var got types.GistComment
		s.APIRequestUnmarshal(t, "GET", commentURI(g.Uuid, anchored.ID), "", nil, &got, 200)
		require.Equal(t, updated, got)

		// the stored code the comment was made on stays too
		after, err := db.GetGistComment(g.ID, anchored.ID)
		require.NoError(t, err)
		require.Equal(t, before.BlobHash, after.BlobHash)
		require.Equal(t, before.Excerpt, after.Excerpt)
	})

	t.Run("LineFieldsIgnored", func(t *testing.T) {
		sha, err := g.ResolveRevision("HEAD")
		require.NoError(t, err)

		var updated types.GistComment
		s.APIRequestUnmarshal(t, "PATCH", commentURI(g.Uuid, c.ID), otherWrite, map[string]interface{}{
			"body": "on a line now?", "path": "file.txt", "commit_id": sha, "line": 1,
		}, &updated, 200)
		require.Equal(t, "on a line now?", updated.Body)
		require.Nil(t, updated.Path)
	})

	t.Run("ArchivedGist", func(t *testing.T) {
		require.NoError(t, g.SetArchived(true))
		defer func() { require.NoError(t, g.SetArchived(false)) }()
		s.APIRequest(t, "PATCH", commentURI(g.Uuid, c.ID), otherWrite, map[string]string{"body": "third version"}, 403)
	})
}

func TestDeleteComment_API(t *testing.T) {
	s := setupGetGist(t)
	s.Register(t, "third")
	s.Logout()

	_, g, _, _ := s.CreateGistAs(t, "owner", "0")
	ownerWrite := apiTokenFor(t, s, "owner", db.ReadWritePermission)
	otherWrite := apiTokenFor(t, s, "other", db.ReadWritePermission)
	otherRead := apiTokenFor(t, s, "other", db.ReadPermission)
	adminWrite := apiTokenFor(t, s, "admin", db.ReadWritePermission)
	thirdWrite := apiTokenFor(t, s, "third", db.ReadWritePermission)

	byAuthor := postCommentAPI(t, s, otherWrite, g.Uuid, "deleted by its author")
	byOwner := postCommentAPI(t, s, otherWrite, g.Uuid, "deleted by the gist owner")
	byAdmin := postCommentAPI(t, s, otherWrite, g.Uuid, "deleted by an admin")

	requireCount := func(t *testing.T, want int) {
		var got types.Gist
		s.APIRequestUnmarshal(t, "GET", "/api/gists/"+g.Uuid, "", nil, &got, 200)
		require.Equal(t, want, got.CommentCount)
	}
	requireCount(t, 3)

	t.Run("Forbidden", func(t *testing.T) {
		s.APIRequest(t, "DELETE", commentURI(g.Uuid, byAuthor.ID), thirdWrite, nil, 403)
		s.APIRequest(t, "DELETE", commentURI(g.Uuid, byAuthor.ID), otherRead, nil, 403)
		s.APIRequest(t, "DELETE", commentURI(g.Uuid, byAuthor.ID), "", nil, 401)
		requireCount(t, 3)
	})

	t.Run("Author", func(t *testing.T) {
		s.APIRequest(t, "DELETE", commentURI(g.Uuid, byAuthor.ID), otherWrite, nil, 204)
		s.APIRequest(t, "GET", commentURI(g.Uuid, byAuthor.ID), "", nil, 404)
		s.APIRequest(t, "DELETE", commentURI(g.Uuid, byAuthor.ID), otherWrite, nil, 404)
		requireCount(t, 2)
	})

	t.Run("GistOwner", func(t *testing.T) {
		s.APIRequest(t, "DELETE", commentURI(g.Uuid, byOwner.ID), ownerWrite, nil, 204)
		requireCount(t, 1)
	})

	t.Run("Admin", func(t *testing.T) {
		s.APIRequest(t, "DELETE", commentURI(g.Uuid, byAdmin.ID), adminWrite, nil, 204)
		requireCount(t, 0)
	})
}

func TestComments_API_Disabled(t *testing.T) {
	s := setupGetGist(t)

	_, g, _, _ := s.CreateGistAs(t, "owner", "0")
	otherWrite := apiTokenFor(t, s, "other", db.ReadWritePermission)
	c := postCommentAPI(t, s, otherWrite, g.Uuid, "hello")

	config.C.DisableComments = true
	defer func() { config.C.DisableComments = false }()

	s.APIRequest(t, "GET", "/api/gists/"+g.Uuid+"/comments", "", nil, 403)
	s.APIRequest(t, "POST", "/api/gists/"+g.Uuid+"/comments", otherWrite, map[string]string{"body": "hi"}, 403)
	s.APIRequest(t, "GET", commentURI(g.Uuid, c.ID), "", nil, 403)
	s.APIRequest(t, "PATCH", commentURI(g.Uuid, c.ID), otherWrite, map[string]string{"body": "hi"}, 403)
	s.APIRequest(t, "DELETE", commentURI(g.Uuid, c.ID), otherWrite, nil, 403)
}

func TestCommentThreads_API(t *testing.T) {
	s := setupGetGist(t)
	s.Register(t, "third")
	s.Logout()

	_, g, _, _ := s.CreateGistAs(t, "owner", "0")
	otherWrite := apiTokenFor(t, s, "other", db.ReadWritePermission)
	thirdWrite := apiTokenFor(t, s, "third", db.ReadWritePermission)
	sha, err := g.ResolveRevision("HEAD")
	require.NoError(t, err)

	var root types.GistComment
	s.APIRequestUnmarshal(t, "POST", "/api/gists/"+g.Uuid+"/comments", otherWrite, map[string]interface{}{
		"body": "on file.txt", "path": "file.txt", "commit_id": sha, "line": 1,
	}, &root, 201)
	require.Nil(t, root.InReplyToID)
	require.False(t, root.Resolved)
	wholeGist := postCommentAPI(t, s, otherWrite, g.Uuid, "on the whole gist")

	var reply types.GistComment
	t.Run("Reply", func(t *testing.T) {
		s.APIRequestUnmarshal(t, "POST", "/api/gists/"+g.Uuid+"/comments", thirdWrite, map[string]interface{}{
			"body": "a reply", "in_reply_to_id": root.ID,
		}, &reply, 201)
		require.Equal(t, root.ID, *reply.InReplyToID)
		require.Nil(t, reply.Path)

		var listed []types.GistComment
		s.APIRequestUnmarshal(t, "GET", "/api/gists/"+g.Uuid+"/comments", "", nil, &listed, 200)
		require.Len(t, listed, 3)
		require.Equal(t, root.ID, *listed[2].InReplyToID)
	})

	t.Run("InvalidReply", func(t *testing.T) {
		for name, body := range map[string]map[string]interface{}{
			"ToCommentOnWholeGist": {"body": "no", "in_reply_to_id": wholeGist.ID},
			"WithLines":            {"body": "no", "in_reply_to_id": root.ID, "path": "file.txt", "commit_id": sha, "line": 1},
		} {
			t.Run(name, func(t *testing.T) {
				s.APIRequest(t, "POST", "/api/gists/"+g.Uuid+"/comments", thirdWrite, body, 422)
			})
		}
	})

	t.Run("AnyCallerCanResolve", func(t *testing.T) {
		var resolved types.GistComment
		s.APIRequestUnmarshal(t, "PATCH", commentURI(g.Uuid, root.ID), thirdWrite, map[string]interface{}{"resolved": true}, &resolved, 200)
		require.True(t, resolved.Resolved)
		require.Equal(t, "on file.txt", resolved.Body)

		var reopened types.GistComment
		s.APIRequestUnmarshal(t, "PATCH", commentURI(g.Uuid, root.ID), thirdWrite, map[string]interface{}{"resolved": false}, &reopened, 200)
		require.False(t, reopened.Resolved)
	})

	t.Run("OnlyTheAuthorChangesTheBody", func(t *testing.T) {
		s.APIRequest(t, "PATCH", commentURI(g.Uuid, root.ID), thirdWrite, map[string]interface{}{"resolved": true, "body": "rewritten"}, 403)
	})

	t.Run("AuthorChangesBodyAndResolves", func(t *testing.T) {
		s.APIRequest(t, "PATCH", commentURI(g.Uuid, root.ID), otherWrite, map[string]interface{}{"resolved": true, "body": ""}, 422)

		var updated types.GistComment
		s.APIRequestUnmarshal(t, "PATCH", commentURI(g.Uuid, root.ID), otherWrite, map[string]interface{}{"resolved": true, "body": "rewritten"}, &updated, 200)
		require.Equal(t, "rewritten", updated.Body)
		require.True(t, updated.Resolved)
	})

	t.Run("OnlyThreadsCanBeResolved", func(t *testing.T) {
		for name, id := range map[string]uint{"WholeGist": wholeGist.ID, "Reply": reply.ID} {
			t.Run(name, func(t *testing.T) {
				s.APIRequest(t, "PATCH", commentURI(g.Uuid, id), otherWrite, map[string]interface{}{"resolved": true}, 422)
			})
		}
	})

	t.Run("ArchivedGist", func(t *testing.T) {
		require.NoError(t, g.SetArchived(true))
		defer func() { require.NoError(t, g.SetArchived(false)) }()
		s.APIRequest(t, "PATCH", commentURI(g.Uuid, root.ID), thirdWrite, map[string]interface{}{"resolved": true}, 403)
	})

	t.Run("DeletingTheThreadDeletesItsReplies", func(t *testing.T) {
		s.APIRequest(t, "DELETE", commentURI(g.Uuid, root.ID), otherWrite, nil, 204)

		var listed []types.GistComment
		s.APIRequestUnmarshal(t, "GET", "/api/gists/"+g.Uuid+"/comments", "", nil, &listed, 200)
		require.Len(t, listed, 1)
		require.Equal(t, wholeGist.ID, listed[0].ID)
	})
}

func TestCellComments_API(t *testing.T) {
	s := setupGetGist(t)
	ownerWrite := apiTokenFor(t, s, "owner", db.ReadWritePermission)
	otherWrite := apiTokenFor(t, s, "other", db.ReadWritePermission)
	uuid := createGistViaAPI(t, s, ownerWrite, map[string]interface{}{
		"title":      "Notebook",
		"visibility": "public",
		"files": fileMap{"analysis.ipynb": {"content": `{"cells": [
			{"id": "intro", "cell_type": "markdown", "metadata": {}, "source": "# Fit"},
			{"id": "fit-1", "cell_type": "code", "metadata": {}, "outputs": [], "execution_count": null, "source": "model = fit()\nmodel.summary()"}
		], "metadata": {}, "nbformat": 4, "nbformat_minor": 5}`}},
	})
	g, err := db.GetGistByUUID(uuid)
	require.NoError(t, err)
	sha, err := g.ResolveRevision("HEAD")
	require.NoError(t, err)

	var created types.GistComment
	s.APIRequestUnmarshal(t, "POST", "/api/gists/"+uuid+"/comments", otherWrite, map[string]interface{}{
		"body": "Too wide a prior", "path": "analysis.ipynb", "commit_id": sha, "cell_id": "fit-1",
	}, &created, 201)
	require.Equal(t, "fit-1", *created.CellID)
	require.Equal(t, "analysis.ipynb", *created.Path)
	require.Equal(t, sha, *created.CommitID)
	require.Nil(t, created.StartLine)
	require.Nil(t, created.Line)

	var reply types.GistComment
	s.APIRequestUnmarshal(t, "POST", "/api/gists/"+uuid+"/comments", ownerWrite, map[string]interface{}{
		"body": "Narrowed it", "in_reply_to_id": created.ID,
	}, &reply, 201)
	require.Nil(t, reply.CellID)

	var onLine types.GistComment
	s.APIRequestUnmarshal(t, "POST", "/api/gists/"+uuid+"/comments", otherWrite, map[string]interface{}{
		"body": "Which draws?", "path": "analysis.ipynb", "commit_id": sha, "cell_id": "fit-1", "start_line": 1, "line": 2,
	}, &onLine, 201)
	require.Equal(t, "fit-1", *onLine.CellID)
	require.Equal(t, uint(1), *onLine.StartLine)
	require.Equal(t, uint(2), *onLine.Line)

	for name, body := range map[string]map[string]interface{}{
		"UnknownCell":        {"body": "no", "path": "analysis.ipynb", "commit_id": sha, "cell_id": "gone"},
		"LinePastCell":       {"body": "no", "path": "analysis.ipynb", "commit_id": sha, "cell_id": "fit-1", "line": 3},
		"LineOfMarkdownCell": {"body": "no", "path": "analysis.ipynb", "commit_id": sha, "cell_id": "intro", "line": 1},
	} {
		t.Run(name, func(t *testing.T) {
			s.APIRequest(t, "POST", "/api/gists/"+uuid+"/comments", otherWrite, body, 422)
		})
	}
}
