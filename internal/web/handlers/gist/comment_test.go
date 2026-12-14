package gist_test

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thomiceli/opengist/internal/config"
	"github.com/thomiceli/opengist/internal/db"
	"github.com/thomiceli/opengist/internal/git"
	webtest "github.com/thomiceli/opengist/internal/web/test"
	"gorm.io/gorm"
)

func postComment(t *testing.T, s *webtest.Server, username, identifier, content string, expectedCode int) *db.GistComment {
	s.Request(t, "POST", "/"+username+"/"+identifier+"/comments", url.Values{"content": {content}}, expectedCode)

	gist, err := db.GetGist(username, identifier)
	require.NoError(t, err)
	comments, err := gist.GetComments(db.AllComments)
	require.NoError(t, err)
	if len(comments) == 0 {
		return nil
	}
	return comments[len(comments)-1]
}

// getBodyWithCookie returns the body of the page at uri, requested with the
// given cookie.
func getBodyWithCookie(t *testing.T, s *webtest.Server, uri string, cookie string) string {
	resp := s.RequestWithHeaders(t, "GET", uri, nil, 200, map[string]string{"Cookie": cookie})
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return string(body)
}

func commentPath(username, identifier string, comment *db.GistComment) string {
	return "/" + username + "/" + identifier + "/comments/" + strconv.FormatUint(uint64(comment.ID), 10)
}

func requireNbComments(t *testing.T, username, identifier string, expected int) {
	gist, err := db.GetGist(username, identifier)
	require.NoError(t, err)
	require.Equal(t, expected, gist.NbComments)
	count, err := gist.CountComments(db.AllComments)
	require.NoError(t, err)
	require.Equal(t, int64(expected), count)
}

func TestCreateComment(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	s.Register(t, "thomas")
	s.Register(t, "alice")

	t.Run("Create", func(t *testing.T) {
		_, _, username, identifier := s.CreateGist(t, "0")

		s.Login(t, "alice")
		resp := s.Request(t, "POST", "/"+username+"/"+identifier+"/comments", url.Values{"content": {"**Nice** gist!\r\nThanks\r\n\r\n"}}, 302)

		gist, err := db.GetGist(username, identifier)
		require.NoError(t, err)
		comments, err := gist.GetComments(db.AllComments)
		require.NoError(t, err)
		require.Len(t, comments, 1)
		require.Equal(t, "**Nice** gist!\nThanks", comments[0].Content)
		require.Equal(t, "alice", comments[0].User.Username)
		require.False(t, comments[0].IsEdited())
		require.Equal(t, "/"+username+"/"+identifier+"#comment-"+strconv.FormatUint(uint64(comments[0].ID), 10), resp.Header.Get("Location"))
		requireNbComments(t, username, identifier, 1)

		resp = s.Request(t, "GET", "/"+username+"/"+identifier, nil, 200)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Contains(t, string(body), `id="comment-`+strconv.FormatUint(uint64(comments[0].ID), 10)+`"`)
		require.Contains(t, string(body), "<strong>Nice</strong> gist!")
	})

	t.Run("RendersSafeMarkdown", func(t *testing.T) {
		_, _, username, identifier := s.CreateGist(t, "0")

		s.Login(t, "alice")
		postComment(t, s, username, identifier, `<script>alert(1)</script> [link](javascript:alert(1))`, 302)

		resp := s.Request(t, "GET", "/"+username+"/"+identifier, nil, 200)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NotContains(t, string(body), "<script>alert(1)</script>")
		require.NotContains(t, string(body), `href="javascript:alert(1)"`)
	})

	t.Run("EmptyContent", func(t *testing.T) {
		_, _, username, identifier := s.CreateGist(t, "0")

		s.Login(t, "alice")
		resp := s.Request(t, "POST", "/"+username+"/"+identifier+"/comments", url.Values{"content": {" \r\n\t "}}, 302)
		require.Equal(t, "/"+username+"/"+identifier+"#comments", resp.Header.Get("Location"))
		requireNbComments(t, username, identifier, 0)
	})

	t.Run("TooLong", func(t *testing.T) {
		_, _, username, identifier := s.CreateGist(t, "0")

		s.Login(t, "alice")
		s.Request(t, "POST", "/"+username+"/"+identifier+"/comments", url.Values{"content": {strings.Repeat("a", 3001)}}, 302)
		requireNbComments(t, username, identifier, 0)
	})

	t.Run("MaxLength", func(t *testing.T) {
		_, _, username, identifier := s.CreateGist(t, "0")

		s.Login(t, "alice")
		postComment(t, s, username, identifier, strings.Repeat("a", 3000), 302)
		// The limit counts characters, not bytes
		postComment(t, s, username, identifier, strings.Repeat("é", 3000), 302)
		requireNbComments(t, username, identifier, 2)
	})

	t.Run("NoAuth", func(t *testing.T) {
		_, _, username, identifier := s.CreateGist(t, "0")

		s.Logout()
		resp := s.Request(t, "POST", "/"+username+"/"+identifier+"/comments", url.Values{"content": {"hello"}}, 302)
		require.Equal(t, "/-/all", resp.Header.Get("Location"))
		requireNbComments(t, username, identifier, 0)
	})

	t.Run("UnlistedGist", func(t *testing.T) {
		_, _, username, identifier := s.CreateGist(t, "1")

		s.Login(t, "alice")
		require.NotNil(t, postComment(t, s, username, identifier, "hello", 302))
		requireNbComments(t, username, identifier, 1)
	})

	t.Run("PrivateGist", func(t *testing.T) {
		_, _, username, identifier := s.CreateGist(t, "2")

		s.Login(t, "alice")
		s.Request(t, "POST", "/"+username+"/"+identifier+"/comments", url.Values{"content": {"hello"}}, 404)
		requireNbComments(t, username, identifier, 0)

		s.Login(t, "thomas")
		require.NotNil(t, postComment(t, s, username, identifier, "note to self", 302))
		requireNbComments(t, username, identifier, 1)
	})

	t.Run("Anchor", func(t *testing.T) {
		_, gist, username, identifier := s.CreateGist(t, "0")
		sha, err := gist.ResolveRevision("HEAD")
		require.NoError(t, err)

		s.Login(t, "alice")
		resp := s.Request(t, "POST", "/"+username+"/"+identifier+"/comments", url.Values{
			"content":    {"On this line"},
			"file_name":  {"file.txt"},
			"commit_sha": {sha},
			"line_start": {"1"},
			"line_end":   {"1"},
		}, 302)

		comments, err := gist.GetComments(db.AllComments)
		require.NoError(t, err)
		require.Len(t, comments, 1)
		require.Equal(t, &db.Anchor{FileName: "file.txt", CommitSha: sha, LineStart: 1, LineEnd: 1}, comments[0].Anchor())
		require.Equal(t, "hello world", *comments[0].Excerpt)

		gistPath := "/" + username + "/" + identifier
		commentAnchor := "#comment-" + strconv.FormatUint(uint64(comments[0].ID), 10)
		require.Equal(t, gistPath+commentAnchor, resp.Header.Get("Location"))
		resp = s.Request(t, "GET", commentPath(username, identifier, comments[0]), nil, 302)
		require.Equal(t, gistPath+commentAnchor, resp.Header.Get("Location"))

		resp = s.Request(t, "GET", gistPath, nil, 200)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		// the thread is the row right after line 1
		require.Regexp(t, `(?s)id="file-file-txt-1"[^<]*</td><td class="line-code[^>]*>[^<]*</td></tr><tr class="line-thread">.*id="`+commentAnchor[1:]+`"`, string(body))
		require.NotContains(t, string(body), "comment-outdated")
		require.Contains(t, string(body), `href="/`+username+"/"+identifier+"/rev/"+sha+`#file-file-txt-1"`)
		require.Contains(t, string(body), "file.txt:1 @ "+sha[:7])
	})

	t.Run("InvalidLineAnchor", func(t *testing.T) {
		_, gist, username, identifier := s.CreateGist(t, "0")
		sha, err := gist.ResolveRevision("HEAD")
		require.NoError(t, err)

		s.Login(t, "alice")
		resp := s.Request(t, "POST", "/"+username+"/"+identifier+"/comments", url.Values{
			"content":    {"Past the end"},
			"file_name":  {"file.txt"},
			"commit_sha": {sha},
			"line_start": {"1"},
			"line_end":   {"2"},
		}, 302)
		require.Equal(t, "/"+username+"/"+identifier+"#comments", resp.Header.Get("Location"))
		requireNbComments(t, username, identifier, 0)

		// the test server keeps only the session cookie, so send the flash back
		var flashCookie string
		for _, cookie := range resp.Cookies() {
			if cookie.Name == "flash" {
				flashCookie = cookie.Name + "=" + cookie.Value
			}
		}
		require.NotEmpty(t, flashCookie)
		resp = s.RequestWithHeaders(t, "GET", "/"+username+"/"+identifier, nil, 200, map[string]string{"Cookie": flashCookie})
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Contains(t, string(body), "The commented lines do not exist in this file at this revision")
	})

	t.Run("PartialLineAnchor", func(t *testing.T) {
		_, _, username, identifier := s.CreateGist(t, "0")

		s.Login(t, "alice")
		resp := s.Request(t, "POST", "/"+username+"/"+identifier+"/comments", url.Values{
			"content":    {"Which line?"},
			"line_start": {"1"},
		}, 302)
		require.Equal(t, "/"+username+"/"+identifier+"#comments", resp.Header.Get("Location"))
		requireNbComments(t, username, identifier, 0)
	})

	t.Run("LineRangeLabel", func(t *testing.T) {
		s.Login(t, "thomas")
		resp := s.Request(t, "POST", "/", url.Values{
			"title":   {"Range"},
			"name":    {"main.py"},
			"content": {"a = 1\nb = 2\nc = 3"},
			"private": {"0"},
		}, 302)
		gistPath := resp.Header.Get("Location")
		location := strings.Split(strings.TrimPrefix(gistPath, "/"), "/")
		gist, err := db.GetGist(location[0], location[1])
		require.NoError(t, err)
		sha, err := gist.ResolveRevision("HEAD")
		require.NoError(t, err)

		s.Login(t, "alice")
		s.Request(t, "POST", gistPath+"/comments", url.Values{
			"content":    {"On these lines"},
			"file_name":  {"main.py"},
			"commit_sha": {sha},
			"line_start": {"2"},
			"line_end":   {"3"},
		}, 302)

		resp = s.Request(t, "GET", gistPath, nil, 200)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Contains(t, string(body), "main.py:2-3 @ "+sha[:7])
		require.Contains(t, string(body), "/rev/"+sha+`#file-main-py-2-3"`)
	})

	t.Run("ArchivedGist", func(t *testing.T) {
		_, _, username, identifier := s.CreateGist(t, "0")

		s.Login(t, "thomas")
		s.Request(t, "POST", "/"+username+"/"+identifier+"/archive", nil, 302)

		s.Login(t, "alice")
		s.Request(t, "POST", "/"+username+"/"+identifier+"/comments", url.Values{"content": {"hello"}}, 403)
		requireNbComments(t, username, identifier, 0)
	})

	t.Run("CommentsDisabled", func(t *testing.T) {
		_, _, username, identifier := s.CreateGist(t, "0")

		s.Login(t, "alice")
		comment := postComment(t, s, username, identifier, "visible before disabling", 302)

		getBody := func(uri string) string {
			resp := s.Request(t, "GET", uri, nil, 200)
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			return string(body)
		}
		// The comment count shown in gist lists
		require.Contains(t, getBody("/-/all"), `title="Comments"`)

		config.C.DisableComments = true
		defer func() {
			config.C.DisableComments = false
		}()

		s.Request(t, "POST", "/"+username+"/"+identifier+"/comments", url.Values{"content": {"hello"}}, 403)
		requireNbComments(t, username, identifier, 1)
		s.Request(t, "GET", "/"+username+"/"+identifier+"/comments", nil, 403)
		s.Request(t, "GET", commentPath(username, identifier, comment), nil, 403)

		body := getBody("/" + username + "/" + identifier)
		require.NotContains(t, body, "visible before disabling")
		require.NotContains(t, body, `id="comments"`)
		// Nor the link to the comments page in the sidebar
		require.NotContains(t, body, "/"+username+"/"+identifier+"/comments")
		require.NotContains(t, getBody("/-/all"), `title="Comments"`)
	})
}

func TestEditComment(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	s.Register(t, "thomas")
	s.Register(t, "alice")
	s.Register(t, "bob")

	t.Run("Author", func(t *testing.T) {
		_, _, username, identifier := s.CreateGist(t, "0")

		s.Login(t, "alice")
		comment := postComment(t, s, username, identifier, "first version", 302)

		resp := s.Request(t, "POST", commentPath(username, identifier, comment)+"/edit", url.Values{"content": {"second version"}}, 302)
		require.Equal(t, "/"+username+"/"+identifier+"#comment-"+strconv.FormatUint(uint64(comment.ID), 10), resp.Header.Get("Location"))

		edited, err := db.GetGistComment(comment.GistID, comment.ID)
		require.NoError(t, err)
		require.Equal(t, "second version", edited.Content)
		requireNbComments(t, username, identifier, 1)
	})

	t.Run("EmptyContent", func(t *testing.T) {
		_, _, username, identifier := s.CreateGist(t, "0")

		s.Login(t, "alice")
		comment := postComment(t, s, username, identifier, "first version", 302)
		s.Request(t, "POST", commentPath(username, identifier, comment)+"/edit", url.Values{"content": {"  "}}, 302)

		edited, err := db.GetGistComment(comment.GistID, comment.ID)
		require.NoError(t, err)
		require.Equal(t, "first version", edited.Content)
	})

	t.Run("OnlyAuthor", func(t *testing.T) {
		_, _, username, identifier := s.CreateGist(t, "0")

		s.Login(t, "alice")
		comment := postComment(t, s, username, identifier, "first version", 302)

		// neither another user, nor the gist owner (also the admin here) can edit it
		s.Login(t, "bob")
		s.Request(t, "POST", commentPath(username, identifier, comment)+"/edit", url.Values{"content": {"hacked"}}, 403)
		s.Login(t, "thomas")
		s.Request(t, "POST", commentPath(username, identifier, comment)+"/edit", url.Values{"content": {"hacked"}}, 403)

		edited, err := db.GetGistComment(comment.GistID, comment.ID)
		require.NoError(t, err)
		require.Equal(t, "first version", edited.Content)
	})

	t.Run("ArchivedGist", func(t *testing.T) {
		_, _, username, identifier := s.CreateGist(t, "0")

		s.Login(t, "alice")
		comment := postComment(t, s, username, identifier, "first version", 302)

		s.Login(t, "thomas")
		s.Request(t, "POST", "/"+username+"/"+identifier+"/archive", nil, 302)

		s.Login(t, "alice")
		s.Request(t, "POST", commentPath(username, identifier, comment)+"/edit", url.Values{"content": {"second version"}}, 403)
	})

	t.Run("CommentOfAnotherGist", func(t *testing.T) {
		_, _, username, identifier := s.CreateGist(t, "0")
		_, _, otherUsername, otherIdentifier := s.CreateGistAs(t, "bob", "0")

		s.Login(t, "alice")
		comment := postComment(t, s, username, identifier, "first version", 302)
		s.Request(t, "POST", commentPath(otherUsername, otherIdentifier, comment)+"/edit", url.Values{"content": {"second version"}}, 404)
		s.Request(t, "POST", "/"+username+"/"+identifier+"/comments/notanumber/edit", url.Values{"content": {"second version"}}, 404)
	})
}

func TestDeleteComment(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	s.Register(t, "thomas") // admin, as the first user
	s.Register(t, "alice")
	s.Register(t, "bob")

	t.Run("Author", func(t *testing.T) {
		_, _, username, identifier := s.CreateGist(t, "0")

		s.Login(t, "alice")
		comment := postComment(t, s, username, identifier, "hello", 302)
		postComment(t, s, username, identifier, "hello again", 302)
		requireNbComments(t, username, identifier, 2)

		resp := s.Request(t, "POST", commentPath(username, identifier, comment)+"/delete", nil, 302)
		require.Equal(t, "/"+username+"/"+identifier+"#comments", resp.Header.Get("Location"))
		requireNbComments(t, username, identifier, 1)

		// already deleted
		s.Request(t, "POST", commentPath(username, identifier, comment)+"/delete", nil, 404)
		requireNbComments(t, username, identifier, 1)
	})

	t.Run("LineComment", func(t *testing.T) {
		_, gist, username, identifier := s.CreateGist(t, "0")
		sha, err := gist.ResolveRevision("HEAD")
		require.NoError(t, err)

		s.Login(t, "alice")
		s.Request(t, "POST", "/"+username+"/"+identifier+"/comments", url.Values{
			"content":    {"On this line"},
			"file_name":  {"file.txt"},
			"commit_sha": {sha},
			"line_start": {"1"},
			"line_end":   {"1"},
		}, 302)
		comments, err := gist.GetComments(db.AllComments)
		require.NoError(t, err)
		require.Len(t, comments, 1)
		requireNbComments(t, username, identifier, 1)

		resp := s.Request(t, "POST", commentPath(username, identifier, comments[0])+"/delete", nil, 302)
		require.Equal(t, "/"+username+"/"+identifier+"#comments", resp.Header.Get("Location"))
		requireNbComments(t, username, identifier, 0)
	})

	t.Run("GistOwner", func(t *testing.T) {
		_, _, username, identifier := s.CreateGistAs(t, "bob", "0")

		s.Login(t, "alice")
		comment := postComment(t, s, username, identifier, "hello", 302)

		s.Login(t, "bob")
		s.Request(t, "POST", commentPath(username, identifier, comment)+"/delete", nil, 302)
		requireNbComments(t, username, identifier, 0)
	})

	t.Run("Admin", func(t *testing.T) {
		_, _, username, identifier := s.CreateGistAs(t, "bob", "0")

		s.Login(t, "alice")
		comment := postComment(t, s, username, identifier, "hello", 302)

		s.Login(t, "thomas")
		s.Request(t, "POST", commentPath(username, identifier, comment)+"/delete", nil, 302)
		requireNbComments(t, username, identifier, 0)
	})

	t.Run("OtherUser", func(t *testing.T) {
		_, _, username, identifier := s.CreateGist(t, "0")

		s.Login(t, "alice")
		comment := postComment(t, s, username, identifier, "hello", 302)

		s.Login(t, "bob")
		s.Request(t, "POST", commentPath(username, identifier, comment)+"/delete", nil, 403)
		s.Logout()
		s.Request(t, "POST", commentPath(username, identifier, comment)+"/delete", nil, 302)
		requireNbComments(t, username, identifier, 1)
	})

	t.Run("ArchivedGist", func(t *testing.T) {
		_, _, username, identifier := s.CreateGist(t, "0")

		s.Login(t, "alice")
		comment := postComment(t, s, username, identifier, "hello", 302)

		s.Login(t, "thomas")
		s.Request(t, "POST", "/"+username+"/"+identifier+"/archive", nil, 302)

		s.Login(t, "alice")
		s.Request(t, "POST", commentPath(username, identifier, comment)+"/delete", nil, 302)
		requireNbComments(t, username, identifier, 0)
	})
}

func TestCommentsCleanup(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	s.Register(t, "thomas")
	s.Register(t, "alice")
	s.Register(t, "bob")

	t.Run("DeleteAuthor", func(t *testing.T) {
		_, _, username, identifier := s.CreateGist(t, "0")
		_, _, otherUsername, otherIdentifier := s.CreateGistAs(t, "alice", "0")

		s.Login(t, "bob")
		postComment(t, s, username, identifier, "first", 302)
		postComment(t, s, username, identifier, "second", 302)
		postComment(t, s, otherUsername, otherIdentifier, "third", 302)
		s.Login(t, "alice")
		postComment(t, s, username, identifier, "fourth", 302)

		bob, err := db.GetUserByUsername("bob")
		require.NoError(t, err)
		require.NoError(t, bob.Delete())

		requireNbComments(t, username, identifier, 1)
		requireNbComments(t, otherUsername, otherIdentifier, 0)
	})

	t.Run("DeleteAuthorOfThreads", func(t *testing.T) {
		_, gist, username, identifier := s.CreateGist(t, "0")
		sha, err := gist.ResolveRevision("HEAD")
		require.NoError(t, err)
		postLineComment := func(content string) *db.GistComment {
			s.Request(t, "POST", "/"+username+"/"+identifier+"/comments", url.Values{
				"content":    {content},
				"file_name":  {"file.txt"},
				"commit_sha": {sha},
				"line_start": {"1"},
				"line_end":   {"1"},
			}, 302)
			comments, err := gist.GetComments(db.AllComments)
			require.NoError(t, err)
			return comments[len(comments)-1]
		}
		postReply := func(parent *db.GistComment, content string) {
			s.Request(t, "POST", "/"+username+"/"+identifier+"/comments", url.Values{
				"content":   {content},
				"parent_id": {strconv.FormatUint(uint64(parent.ID), 10)},
			}, 302)
		}

		// carol's thread, with replies from alice and thomas, goes with carol.
		// alice's thread stays, without carol's reply to it.
		s.Register(t, "carol")
		s.Login(t, "carol")
		carolsThread := postLineComment("carol's thread")
		s.Login(t, "alice")
		alicesThread := postLineComment("alice's thread")
		postReply(carolsThread, "alice to carol")
		s.Login(t, "thomas")
		postReply(carolsThread, "thomas to carol")
		s.Login(t, "carol")
		postReply(alicesThread, "carol to alice")
		requireNbComments(t, username, identifier, 5)

		carol, err := db.GetUserByUsername("carol")
		require.NoError(t, err)
		require.NoError(t, carol.Delete())

		requireNbComments(t, username, identifier, 1)
		remaining, err := gist.GetComments(db.AllComments)
		require.NoError(t, err)
		require.Equal(t, alicesThread.ID, remaining[0].ID)
	})

	t.Run("DeleteGist", func(t *testing.T) {
		_, gist, username, identifier := s.CreateGist(t, "0")

		s.Login(t, "alice")
		comment := postComment(t, s, username, identifier, "hello", 302)

		s.Login(t, "thomas")
		s.Request(t, "POST", "/"+username+"/"+identifier+"/delete", nil, 302)

		_, err := db.GetGistComment(gist.ID, comment.ID)
		require.Error(t, err)
	})
}

func TestCommentsPagination(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	s.Register(t, "thomas")
	s.Register(t, "alice")

	s.Login(t, "thomas")
	_, gist, username, identifier := s.CreateGist(t, "0")
	gistPath := "/" + username + "/" + identifier

	alice, err := db.GetUserByUsername("alice")
	require.NoError(t, err)

	sha, err := gist.ResolveRevision("HEAD")
	require.NoError(t, err)
	files, _, err := gist.Files(sha, false)
	require.NoError(t, err)
	fileTxtHash := files[slices.IndexFunc(files, func(file *git.File) bool { return file.Filename == "file.txt" })].Hash

	// 36 comments: the gist page shows the last 5, the comments page lists the
	// first 30 on page 1 and the last 6 on page 2. A line comment after every
	// sixth one is placed inline, so it is left out of both, and of the
	// positions they are paged by.
	comments := make([]*db.GistComment, 36)
	for i := range comments {
		comments[i] = &db.GistComment{GistID: gist.ID, UserID: alice.ID, Content: fmt.Sprintf("Comment %02d.", i+1)}
		require.NoError(t, comments[i].Create())

		if (i+1)%6 == 0 {
			lineComment := &db.GistComment{GistID: gist.ID, UserID: alice.ID, Content: fmt.Sprintf("Line comment %02d.", i+1)}
			lineComment.SetAnchor(db.Anchor{FileName: "file.txt", CommitSha: sha, LineStart: 1, LineEnd: 1})
			lineComment.SetAnchoredCode(fileTxtHash, "hello world")
			require.NoError(t, lineComment.Create())
		}
	}
	commentId := func(nb int) string {
		return strconv.FormatUint(uint64(comments[nb-1].ID), 10)
	}
	getBody := func(uri string) string {
		resp := s.Request(t, "GET", uri, nil, 200)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return string(body)
	}

	t.Run("GistPageShowsLastComments", func(t *testing.T) {
		body := getBody(gistPath)
		require.NotContains(t, body, "Comment 31.")
		for nb := 32; nb <= 36; nb++ {
			require.Contains(t, body, fmt.Sprintf("Comment %02d.", nb))
		}
		require.Contains(t, body, "View more comments")
	})

	t.Run("NoViewMoreWithFewComments", func(t *testing.T) {
		_, other, otherUsername, otherIdentifier := s.CreateGist(t, "0")
		for nb := 1; nb <= 5; nb++ {
			require.NoError(t, (&db.GistComment{GistID: other.ID, UserID: alice.ID, Content: fmt.Sprintf("Other %d.", nb)}).Create())
		}

		body := getBody("/" + otherUsername + "/" + otherIdentifier)
		for nb := 1; nb <= 5; nb++ {
			require.Contains(t, body, fmt.Sprintf("Other %d.", nb))
		}
		require.NotContains(t, body, "View more comments")
	})

	t.Run("CommentsPage", func(t *testing.T) {
		body := getBody(gistPath + "/comments")
		require.Contains(t, body, "Comment 01.")
		require.Contains(t, body, "Comment 30.")
		require.NotContains(t, body, "Comment 31.")
		require.NotContains(t, body, "Line comment")

		body = getBody(gistPath + "/comments?page=2")
		require.NotContains(t, body, "Comment 30.")
		require.Contains(t, body, "Comment 31.")
		require.Contains(t, body, "Comment 36.")
		require.NotContains(t, body, "Line comment")

		s.Request(t, "GET", gistPath+"/comments?page=3", nil, 404)
	})

	t.Run("Permalink", func(t *testing.T) {
		for nb, location := range map[int]string{
			1:  gistPath + "/comments?page=1#comment-" + commentId(1),
			31: gistPath + "/comments?page=2#comment-" + commentId(31),
			32: gistPath + "#comment-" + commentId(32),
			36: gistPath + "#comment-" + commentId(36),
		} {
			resp := s.Request(t, "GET", gistPath+"/comments/"+commentId(nb), nil, 302)
			require.Equal(t, location, resp.Header.Get("Location"))
		}

		s.Request(t, "GET", gistPath+"/comments/999999", nil, 404)
	})

	t.Run("EditOldComment", func(t *testing.T) {
		s.Login(t, "alice")
		resp := s.Request(t, "POST", gistPath+"/comments/"+commentId(1)+"/edit", url.Values{"content": {"Comment 01, edited."}}, 302)
		require.Equal(t, gistPath+"/comments?page=1#comment-"+commentId(1), resp.Header.Get("Location"))
	})

	t.Run("DeleteOldComment", func(t *testing.T) {
		s.Login(t, "alice")
		resp := s.Request(t, "POST", gistPath+"/comments/"+commentId(31)+"/delete", nil, 302)
		require.Equal(t, gistPath+"/comments?page=2", resp.Header.Get("Location"))
		// 35 comments left, and the 6 line comments
		requireNbComments(t, username, identifier, 41)
	})
}

func TestLineCommentPlacement(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	s.Register(t, "thomas")
	s.Register(t, "alice")
	_, gist, username, identifier := s.CreateGist(t, "0")
	gistPath := "/" + username + "/" + identifier
	firstSha, err := gist.ResolveRevision("HEAD")
	require.NoError(t, err)

	s.Login(t, "alice")
	s.Request(t, "POST", gistPath+"/comments", url.Values{
		"content":    {"On this line"},
		"file_name":  {"file.txt"},
		"commit_sha": {firstSha},
		"line_start": {"1"},
		"line_end":   {"1"},
	}, 302)
	comments, err := gist.GetComments(db.AllComments)
	require.NoError(t, err)
	require.Len(t, comments, 1)
	commentAnchor := "comment-" + strconv.FormatUint(uint64(comments[0].ID), 10)
	commentId := `id="` + commentAnchor + `"`

	getBody := func(uri string) string {
		resp := s.Request(t, "GET", uri, nil, 200)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return string(body)
	}
	editGist := func(fileTxt, otherfileTxt string) {
		s.Login(t, "thomas")
		s.Request(t, "POST", gistPath+"/edit", url.Values{
			"title":   {"Test"},
			"name":    {"file.txt", "otherfile.txt"},
			"content": {fileTxt, otherfileTxt},
		}, 302)
	}

	t.Run("InlineAfterEditToAnotherFile", func(t *testing.T) {
		editGist("hello world", "other content, edited")

		body := getBody(gistPath)
		require.Contains(t, body, `<tr class="line-thread">`)
		require.Contains(t, body, commentId)
		require.NotContains(t, body, "comment-outdated")
	})

	t.Run("OutdatedAfterEditToItsFile", func(t *testing.T) {
		editGist("hello there", "other content, edited")

		body := getBody(gistPath)
		require.NotContains(t, body, `<tr class="line-thread">`)
		require.Contains(t, body, commentId)
		require.Contains(t, body, `class="comment-outdated`)
		require.Contains(t, body, ">hello world</pre>")

		require.Contains(t, getBody(gistPath+"/comments"), commentId)
		resp := s.Request(t, "GET", commentPath(username, identifier, comments[0]), nil, 302)
		require.Equal(t, gistPath+"#"+commentAnchor, resp.Header.Get("Location"))
	})

	t.Run("InlineAtItsRevision", func(t *testing.T) {
		body := getBody(gistPath + "/rev/" + firstSha)
		require.Contains(t, body, `<tr class="line-thread">`)
		// outdated at HEAD, but shown inline here, so not also in the bottom list
		require.Equal(t, 1, strings.Count(body, commentId))
		require.NotContains(t, body, "comment-outdated")
	})

	t.Run("OutdatedAtHeadAndAtTheRevision", func(t *testing.T) {
		thereSha, err := gist.ResolveRevision("HEAD")
		require.NoError(t, err)
		editGist("hello again", "other content, edited")

		body := getBody(gistPath + "/rev/" + thereSha)
		require.NotContains(t, body, `<tr class="line-thread">`)
		require.Equal(t, 1, strings.Count(body, commentId))
		require.Contains(t, body, `class="comment-outdated`)
	})

	t.Run("WithoutBlobHashIsOutdated", func(t *testing.T) {
		alice, err := db.GetUserByUsername("alice")
		require.NoError(t, err)
		headSha, err := gist.ResolveRevision("HEAD")
		require.NoError(t, err)
		comment := &db.GistComment{GistID: gist.ID, UserID: alice.ID, Content: "No blob hash"}
		comment.SetAnchor(db.Anchor{FileName: "file.txt", CommitSha: headSha, LineStart: 1, LineEnd: 1})
		require.NoError(t, comment.Create())
		id := `id="comment-` + strconv.FormatUint(uint64(comment.ID), 10) + `"`

		body := getBody(gistPath)
		require.Equal(t, 1, strings.Count(body, id))
		require.Regexp(t, `(?s)<section id="comments".*`+id, body)
		require.Contains(t, getBody(gistPath+"/comments"), id)
	})

	t.Run("OutdatedBeforeTheLastCommentsIsOnCommentsPage", func(t *testing.T) {
		s.Login(t, "alice")
		// the gist page shows the last 5
		for i := range 5 {
			s.Request(t, "POST", gistPath+"/comments", url.Values{"content": {fmt.Sprintf("Later %d", i)}}, 302)
		}

		resp := s.Request(t, "GET", commentPath(username, identifier, comments[0]), nil, 302)
		require.Equal(t, gistPath+"/comments?page=1#"+commentAnchor, resp.Header.Get("Location"))
	})
}

func TestLineCommentRange(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	s.Register(t, "thomas")
	s.Login(t, "thomas")
	resp := s.Request(t, "POST", "/", url.Values{
		"title":   {"Test"},
		"name":    {"notes.txt"},
		"content": {"one\ntwo\nthree"},
		"private": {"0"},
	}, 302)
	gistPath := resp.Header.Get("Location")
	location := strings.Split(strings.TrimPrefix(gistPath, "/"), "/")
	gist, err := db.GetGist(location[0], location[1])
	require.NoError(t, err)
	sha, err := gist.ResolveRevision("HEAD")
	require.NoError(t, err)

	for _, comment := range []struct{ content, lineStart, lineEnd string }{
		{"First on one and two", "1", "2"},
		{"Then on two", "2", "2"},
	} {
		s.Request(t, "POST", gistPath+"/comments", url.Values{
			"content":    {comment.content},
			"file_name":  {"notes.txt"},
			"commit_sha": {sha},
			"line_start": {comment.lineStart},
			"line_end":   {comment.lineEnd},
		}, 302)
	}

	resp = s.Request(t, "GET", gistPath, nil, 200)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	lineRow := func(line int) string {
		return fmt.Sprintf(`id="file-notes-txt-%d"[^<]*</td><td class="line-code[^>]*>[^<]*</td></tr>`, line)
	}
	// both comments sit under their last line, line 2, in posting order
	require.NotRegexp(t, lineRow(1)+`<tr class="line-thread">`, string(body))
	require.Regexp(t, `(?s)`+lineRow(2)+`<tr class="line-thread">.*First on one and two.*Then on two.*`+lineRow(3), string(body))
}

func TestLineCommentForm(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	s.Register(t, "thomas")
	s.Register(t, "alice")
	_, gist, username, identifier := s.CreateGist(t, "0")
	gistPath := "/" + username + "/" + identifier
	sha, err := gist.ResolveRevision("HEAD")
	require.NoError(t, err)

	getBody := func(uri string) string {
		resp := s.Request(t, "GET", uri, nil, 200)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return string(body)
	}

	t.Run("LoggedIn", func(t *testing.T) {
		s.Login(t, "alice")
		body := getBody(gistPath)
		require.Contains(t, body, `<template id="line-comment-template">`)
		require.Contains(t, body, `name="commit_sha" value="`+sha+`"`)

		// a revision in the URL is posted as the full sha it names
		require.Contains(t, getBody(gistPath+"/rev/"+sha[:7]), `name="commit_sha" value="`+sha+`"`)
	})

	t.Run("TreeRevision", func(t *testing.T) {
		s.Login(t, "alice")
		tree, err := exec.Command("git", "-C", git.RepositoryPath(gist.User.Username, gist.Uuid), "rev-parse", "HEAD^{tree}").Output()
		require.NoError(t, err)
		require.NotContains(t, getBody(gistPath+"/rev/"+strings.TrimSpace(string(tree))), `id="line-comment-template"`)
	})

	t.Run("CommitOutsideHistory", func(t *testing.T) {
		s.Login(t, "alice")
		dangling := git.DanglingCommit(t, gist.User.Username, gist.Uuid)
		require.NotContains(t, getBody(gistPath+"/rev/"+dangling), `id="line-comment-template"`)
	})

	t.Run("LoggedOut", func(t *testing.T) {
		s.Logout()
		require.NotContains(t, getBody(gistPath), `id="line-comment-template"`)
	})

	t.Run("ArchivedGist", func(t *testing.T) {
		s.Login(t, "thomas")
		s.Request(t, "POST", gistPath+"/archive", nil, 302)
		require.NotContains(t, getBody(gistPath), `id="line-comment-template"`)
	})
}

func TestCommentThreads(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	s.Register(t, "thomas")
	s.Register(t, "alice")
	s.Register(t, "bob")
	_, gist, username, identifier := s.CreateGist(t, "0")
	gistPath := "/" + username + "/" + identifier
	sha, err := gist.ResolveRevision("HEAD")
	require.NoError(t, err)

	s.Login(t, "alice")
	s.Request(t, "POST", gistPath+"/comments", url.Values{
		"content":    {"Root on line 1"},
		"file_name":  {"file.txt"},
		"commit_sha": {sha},
		"line_start": {"1"},
		"line_end":   {"1"},
	}, 302)
	wholeGist := postComment(t, s, username, identifier, "On the whole gist", 302)
	comments, err := gist.GetComments(db.AllComments)
	require.NoError(t, err)
	root := comments[0]

	reply := func(parentID uint, content string, expectedCode int) *http.Response {
		return s.Request(t, "POST", gistPath+"/comments", url.Values{
			"content":   {content},
			"parent_id": {strconv.FormatUint(uint64(parentID), 10)},
		}, expectedCode)
	}
	getBody := func(t *testing.T) string {
		resp := s.Request(t, "GET", gistPath, nil, 200)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return string(body)
	}
	idAttribute := func(comment *db.GistComment) string {
		return `id="comment-` + strconv.FormatUint(uint64(comment.ID), 10) + `"`
	}
	// the test server keeps only the session cookie, so the flash is sent back
	flashOf := func(t *testing.T, resp *http.Response) string {
		for _, cookie := range resp.Cookies() {
			if cookie.Name == "flash" {
				return getBodyWithCookie(t, s, gistPath, cookie.Name+"="+cookie.Value)
			}
		}
		t.Fatal("no flash cookie")
		return ""
	}

	t.Run("ReplyIsShownInItsThread", func(t *testing.T) {
		s.Login(t, "bob")
		resp := reply(root.ID, "A reply", 302)
		replies, err := gist.GetReplies([]uint{root.ID})
		require.NoError(t, err)
		require.Len(t, replies[root.ID], 1)
		first := replies[root.ID][0]
		require.Equal(t, gistPath+"#comment-"+strconv.FormatUint(uint64(first.ID), 10), resp.Header.Get("Location"))
		requireNbComments(t, username, identifier, 3)

		// in the line's row after its root, and not in the bottom list
		body := getBody(t)
		require.Regexp(t, `(?s)<tr class="line-thread">.*`+idAttribute(root)+`.*`+idAttribute(first)+`.*</td></tr>`, body)
		require.Equal(t, 1, strings.Count(body, idAttribute(first)))

		// the gist owner can delete the thread, and is warned the reply goes too
		s.Login(t, "thomas")
		require.Contains(t, getBody(t), "delete this comment and every reply to it")
		s.Login(t, "bob")

		resp = s.Request(t, "GET", commentPath(username, identifier, first), nil, 302)
		require.Equal(t, gistPath+"#comment-"+strconv.FormatUint(uint64(first.ID), 10), resp.Header.Get("Location"))
	})

	t.Run("RepliesOnlyToLineComments", func(t *testing.T) {
		s.Login(t, "bob")
		replies, err := gist.GetReplies([]uint{root.ID})
		require.NoError(t, err)

		for _, parent := range []*db.GistComment{wholeGist, replies[root.ID][0]} {
			resp := reply(parent.ID, "Not a thread", 302)
			require.Contains(t, flashOf(t, resp), "Replies can only be posted to a comment on lines or a cell")
		}
		requireNbComments(t, username, identifier, 3)
	})

	t.Run("AnyUserCanResolve", func(t *testing.T) {
		s.Login(t, "bob")
		s.Request(t, "POST", commentPath(username, identifier, root)+"/resolve", nil, 302)

		body := getBody(t)
		require.Contains(t, body, `class="comment-resolved`)
		require.Contains(t, body, `class="thread-body space-y-2 hidden"`)
		resolved, err := db.GetGistComment(gist.ID, root.ID)
		require.NoError(t, err)
		require.True(t, resolved.IsResolved())
		require.False(t, resolved.IsEdited())

		s.Request(t, "POST", commentPath(username, identifier, root)+"/unresolve", nil, 302)
		require.NotContains(t, getBody(t), `class="comment-resolved`)
	})

	t.Run("LinksIntoResolvedThreadGoToTheThread", func(t *testing.T) {
		s.Login(t, "bob")
		threadAnchor := gistPath + "#thread-" + strconv.FormatUint(uint64(root.ID), 10)
		resp := s.Request(t, "POST", commentPath(username, identifier, root)+"/resolve", nil, 302)
		require.Equal(t, threadAnchor, resp.Header.Get("Location"))
		require.Contains(t, getBody(t), `id="thread-`+strconv.FormatUint(uint64(root.ID), 10)+`"`)

		replies, err := gist.GetReplies([]uint{root.ID})
		require.NoError(t, err)
		resp = s.Request(t, "GET", commentPath(username, identifier, replies[root.ID][0]), nil, 302)
		require.Equal(t, threadAnchor, resp.Header.Get("Location"))

		s.Request(t, "POST", commentPath(username, identifier, root)+"/unresolve", nil, 302)
	})

	t.Run("OnlyThreadsCanBeResolved", func(t *testing.T) {
		s.Login(t, "bob")
		resp := s.Request(t, "POST", commentPath(username, identifier, wholeGist)+"/resolve", nil, 302)
		require.Contains(t, flashOf(t, resp), "Only a comment on lines or a cell that is not itself a reply can be resolved")
		notResolved, err := db.GetGistComment(gist.ID, wholeGist.ID)
		require.NoError(t, err)
		require.False(t, notResolved.IsResolved())
	})

	t.Run("LoggedOutCannotResolve", func(t *testing.T) {
		s.Logout()
		resp := s.Request(t, "POST", commentPath(username, identifier, root)+"/resolve", nil, 302)
		require.Equal(t, "/-/all", resp.Header.Get("Location"))
		resolved, err := db.GetGistComment(gist.ID, root.ID)
		require.NoError(t, err)
		require.False(t, resolved.IsResolved())
	})

	t.Run("DeletingTheRootDeletesItsReplies", func(t *testing.T) {
		s.Login(t, "thomas")
		reply(root.ID, "A second reply", 302)
		requireNbComments(t, username, identifier, 4)

		s.Request(t, "POST", commentPath(username, identifier, root)+"/delete", nil, 302)
		requireNbComments(t, username, identifier, 1)
	})

	t.Run("ArchivedGist", func(t *testing.T) {
		s.Login(t, "alice")
		s.Request(t, "POST", gistPath+"/comments", url.Values{
			"content":    {"Another root"},
			"file_name":  {"file.txt"},
			"commit_sha": {sha},
			"line_start": {"1"},
			"line_end":   {"1"},
		}, 302)
		comments, err := gist.GetComments(db.AllComments)
		require.NoError(t, err)
		another := comments[len(comments)-1]

		s.Login(t, "thomas")
		s.Request(t, "POST", gistPath+"/archive", nil, 302)
		s.Login(t, "bob")
		reply(another.ID, "Too late", 403)
		s.Request(t, "POST", commentPath(username, identifier, another)+"/resolve", nil, 403)
		require.NotContains(t, getBody(t), `id="comment-reply-`)
	})
}

func TestThreadsInTheBottomList(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	s.Register(t, "thomas")
	s.Register(t, "alice")
	_, gist, username, identifier := s.CreateGist(t, "0")
	gistPath := "/" + username + "/" + identifier
	sha, err := gist.ResolveRevision("HEAD")
	require.NoError(t, err)

	// a thread made outdated by an edit, with more replies than the gist page
	// shows comments, and one comment on the whole gist
	s.Login(t, "alice")
	s.Request(t, "POST", gistPath+"/comments", url.Values{
		"content":    {"Outdated root"},
		"file_name":  {"file.txt"},
		"commit_sha": {sha},
		"line_start": {"1"},
		"line_end":   {"1"},
	}, 302)
	comments, err := gist.GetComments(db.AllComments)
	require.NoError(t, err)
	root := comments[0]
	s.Login(t, "thomas")
	s.Request(t, "POST", gistPath+"/edit", url.Values{
		"title":   {"Test"},
		"name":    {"file.txt", "otherfile.txt"},
		"content": {"changed", "other content"},
	}, 302)

	s.Login(t, "alice")
	var lastReply *http.Response
	for i := range 7 {
		lastReply = s.Request(t, "POST", gistPath+"/comments", url.Values{
			"content":   {fmt.Sprintf("Reply %d", i)},
			"parent_id": {strconv.FormatUint(uint64(root.ID), 10)},
		}, 302)
	}
	wholeGist := postComment(t, s, username, identifier, "On the whole gist", 302)
	requireNbComments(t, username, identifier, 9)

	// two comments in the bottom list, so no link to older ones, and every
	// reply under its root
	resp := s.Request(t, "GET", gistPath, nil, 200)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.NotContains(t, string(body), "View more comments")
	require.Regexp(t, `(?s)<section id="comments".*class="comment-outdated.*Reply 0.*Reply 6.*On the whole gist`, string(body))

	replies, err := gist.GetReplies([]uint{root.ID})
	require.NoError(t, err)
	lastReplyAnchor := "#comment-" + strconv.FormatUint(uint64(replies[root.ID][6].ID), 10)
	require.Equal(t, gistPath+lastReplyAnchor, lastReply.Header.Get("Location"))

	position, err := wholeGist.Position(db.UnplacedComments())
	require.NoError(t, err)
	require.Equal(t, int64(1), position)

	resp = s.Request(t, "GET", gistPath+"/comments", nil, 200)
	body, err = io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Regexp(t, `(?s)Outdated root.*Reply 6.*On the whole gist`, string(body))
}

// TestCommentsPostedByHtmx - a form htmx posts gets the thread back to put in
// place of the old one, and a form that fails is loaded as a page with its
// error.
func TestCommentsPostedByHtmx(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	s.Register(t, "thomas")
	s.Register(t, "alice")
	_, gist, username, identifier := s.CreateGist(t, "0")
	gistPath := "/" + username + "/" + identifier
	sha, err := gist.ResolveRevision("HEAD")
	require.NoError(t, err)
	s.Login(t, "alice")

	htmx := map[string]string{"HX-Request": "true"}
	post := func(t *testing.T, path string, form url.Values) *http.Response {
		return s.RequestWithHeaders(t, "POST", gistPath+path, form, 200, htmx)
	}
	read := func(t *testing.T, resp *http.Response) string {
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return string(body)
	}
	var root *db.GistComment

	t.Run("NewThread", func(t *testing.T) {
		body := read(t, post(t, "/comments", url.Values{
			"content":    {"On line 1"},
			"file_name":  {"file.txt"},
			"commit_sha": {sha},
			"line_start": {"1"},
			"line_end":   {"1"},
		}))
		comments, err := gist.GetComments(db.AllComments)
		require.NoError(t, err)
		require.Len(t, comments, 1)
		root = comments[0]

		require.Regexp(t, `^\s*<div class="line-thread-item" data-line-start="1" data-line-end="1">\s*<div id="thread-`+strconv.FormatUint(uint64(root.ID), 10)+`"`, body)
		require.NotContains(t, body, "<html")
		require.NotContains(t, body, "comment-outdated")
	})

	t.Run("Reply", func(t *testing.T) {
		body := read(t, post(t, "/comments", url.Values{
			"content":   {"A reply"},
			"parent_id": {strconv.FormatUint(uint64(root.ID), 10)},
			"inline":    {"true"},
		}))
		// the whole thread, unwrapped, to replace the one shown
		require.Regexp(t, `^\s*<div id="thread-`+strconv.FormatUint(uint64(root.ID), 10)+`"`, body)
		require.Contains(t, body, "On line 1")
		require.Contains(t, body, "A reply")
	})

	t.Run("ReplyInTheList", func(t *testing.T) {
		body := read(t, post(t, "/comments", url.Values{
			"content":   {"From the list"},
			"parent_id": {strconv.FormatUint(uint64(root.ID), 10)},
		}))
		require.Contains(t, body, "comment-outdated")
	})

	t.Run("Resolve", func(t *testing.T) {
		body := read(t, post(t, "/comments/"+strconv.FormatUint(uint64(root.ID), 10)+"/resolve", url.Values{"inline": {"true"}}))
		// unwrapped, since it replaces a thread already in its wrapper
		require.Regexp(t, `^\s*<div id="thread-`+strconv.FormatUint(uint64(root.ID), 10)+`"`, body)
		require.Contains(t, body, "comment-resolved")
		require.Contains(t, body, "/unresolve")
	})

	t.Run("ResolveAReplyIsLoadedAsAPage", func(t *testing.T) {
		replies, err := gist.GetReplies([]uint{root.ID})
		require.NoError(t, err)
		reply := replies[root.ID][0]

		resp := post(t, "/comments/"+strconv.FormatUint(uint64(reply.ID), 10)+"/resolve", nil)
		// the thread is resolved, so the page shows it, not the reply
		require.Equal(t, gistPath+"#thread-"+strconv.FormatUint(uint64(root.ID), 10), resp.Header.Get("HX-Redirect"))
		require.Empty(t, read(t, resp))
	})

	t.Run("Edit", func(t *testing.T) {
		body := read(t, post(t, "/comments/"+strconv.FormatUint(uint64(root.ID), 10)+"/edit", url.Values{
			"content": {"Edited in place"},
			"inline":  {"true"},
		}))
		require.Regexp(t, `^\s*<div id="thread-`+strconv.FormatUint(uint64(root.ID), 10)+`"`, body)
		require.Contains(t, body, "Edited in place")
	})

	t.Run("DeleteReply", func(t *testing.T) {
		replies, err := gist.GetReplies([]uint{root.ID})
		require.NoError(t, err)
		require.Len(t, replies[root.ID], 2)
		deleted, kept := replies[root.ID][0], replies[root.ID][1]

		body := read(t, post(t, "/comments/"+strconv.FormatUint(uint64(deleted.ID), 10)+"/delete", url.Values{"inline": {"true"}}))
		// what is left of the thread
		require.Regexp(t, `^\s*<div id="thread-`+strconv.FormatUint(uint64(root.ID), 10)+`"`, body)
		require.NotContains(t, body, deleted.Content)
		require.Contains(t, body, kept.Content)
	})

	t.Run("DeleteRoot", func(t *testing.T) {
		thread := postComment(t, s, username, identifier, "To delete", 302)

		resp := post(t, "/comments/"+strconv.FormatUint(uint64(thread.ID), 10)+"/delete", nil)
		require.Empty(t, read(t, resp))
		require.Empty(t, resp.Header.Get("HX-Redirect"))
		_, err := db.GetGistComment(gist.ID, thread.ID)
		require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	})

	t.Run("InvalidIsLoadedAsAPage", func(t *testing.T) {
		before, err := gist.GetComments(db.AllComments)
		require.NoError(t, err)
		resp := post(t, "/comments", url.Values{
			"content":    {"Past the file"},
			"file_name":  {"file.txt"},
			"commit_sha": {sha},
			"line_start": {"9"},
			"line_end":   {"9"},
		})
		require.Equal(t, gistPath+"#comments", resp.Header.Get("HX-Redirect"))
		after, err := gist.GetComments(db.AllComments)
		require.NoError(t, err)
		require.Len(t, after, len(before))

		// the test server keeps only the session cookie, so send the flash back
		var flashCookie string
		for _, cookie := range resp.Cookies() {
			if cookie.Name == "flash" {
				flashCookie = cookie.Name + "=" + cookie.Value
			}
		}
		page := s.RequestWithHeaders(t, "GET", gistPath, nil, 200, map[string]string{"Cookie": flashCookie})
		require.Contains(t, read(t, page), "The commented lines do not exist")
	})

	t.Run("WithoutHtmx", func(t *testing.T) {
		resp := s.Request(t, "POST", gistPath+"/comments/"+strconv.FormatUint(uint64(root.ID), 10)+"/unresolve", nil, 302)
		require.Equal(t, gistPath+"#comment-"+strconv.FormatUint(uint64(root.ID), 10), resp.Header.Get("Location"))
	})
}

func TestCellCommentPlacement(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	notebook := func(fitSource string, withFit bool) string {
		cells := `{"id": "intro", "cell_type": "markdown", "metadata": {}, "source": "# Fit"}`
		if withFit {
			cells += `, {"id": "fit-1", "cell_type": "code", "metadata": {}, "outputs": [], "execution_count": null, "source": "` + fitSource + `"}`
		}
		return `{"cells": [` + cells + `], "metadata": {}, "nbformat": 4, "nbformat_minor": 5}`
	}
	s.Register(t, "thomas")
	s.Register(t, "alice")
	s.Login(t, "thomas")
	resp := s.Request(t, "POST", "/", url.Values{
		"title":   {"Test"},
		"name":    {"analysis.ipynb", "copy.ipynb"},
		"content": {notebook("model = fit()", true), notebook("model = fit()", true)},
		"private": {"0"},
	}, 302)
	gistPath := resp.Header.Get("Location")
	location := strings.Split(strings.TrimPrefix(gistPath, "/"), "/")
	gist, err := db.GetGist(location[0], location[1])
	require.NoError(t, err)
	firstSha, err := gist.ResolveRevision("HEAD")
	require.NoError(t, err)

	getBody := func(uri string) string {
		resp := s.Request(t, "GET", uri, nil, 200)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return string(body)
	}
	// copy.ipynb keeps a cell fit-1 throughout
	editNotebook := func(content string) {
		s.Login(t, "thomas")
		s.Request(t, "POST", gistPath+"/edit", url.Values{
			"title":   {"Test"},
			"name":    {"analysis.ipynb", "copy.ipynb"},
			"content": {content, notebook("model = fit()", true)},
		}, 302)
	}
	// threadsOn returns the threads the page renders on the cell cellID
	threadsOn := func(body string, cellID string) string {
		start := strings.Index(body, `data-cell-id="`+cellID+`"`)
		if start < 0 {
			return ""
		}
		block := body[start:]
		if end := strings.Index(block[1:], "data-cell-id="); end >= 0 {
			block = block[:end+1]
		}
		return block
	}
	onLineOne := func(comment *db.GistComment) string {
		return `<div class="cell-thread-item" data-line-start="1" data-line-end="1">\s*<div id="thread-` + strconv.FormatUint(uint64(comment.ID), 10) + `"`
	}
	// the thread is the first in the cell's container, shown until the
	// browser moves it under the cell
	placedOnFit := func(comment *db.GistComment) string {
		return `<div class="cell-threads[^"]*">\s*<div class="cell-thread[^"]*" data-cell-id="fit-1">\s*<div class="cell-thread-item">\s*<div id="thread-` + strconv.FormatUint(uint64(comment.ID), 10) + `"`
	}

	s.Login(t, "alice")
	resp = s.Request(t, "POST", gistPath+"/comments", url.Values{
		"content":    {"Too wide a prior"},
		"file_name":  {"analysis.ipynb"},
		"commit_sha": {firstSha},
		"cell_id":    {"fit-1"},
	}, 302)
	comments, err := gist.GetComments(db.AllComments)
	require.NoError(t, err)
	require.Len(t, comments, 1)
	commentAnchor := "comment-" + strconv.FormatUint(uint64(comments[0].ID), 10)
	commentId := `id="` + commentAnchor + `"`
	require.Equal(t, gistPath+"#"+commentAnchor, resp.Header.Get("Location"))

	t.Run("PlacedOnItsCell", func(t *testing.T) {
		body := getBody(gistPath)
		require.Regexp(t, placedOnFit(comments[0]), body)
		require.NotContains(t, body, "comment-outdated")
	})

	t.Run("CellCommentFormOffered", func(t *testing.T) {
		s.Login(t, "alice")
		body := getBody(gistPath)
		require.Contains(t, body, `<div class="jupyter notebook p-6" data-filename="analysis.ipynb">`)
		require.Regexp(t, `(?s)<template id="cell-comment-template">.*name="commit_sha" value="`+firstSha+`".*name="cell_id"`, body)

		s.Logout()
		require.NotContains(t, getBody(gistPath), "cell-comment-template")
	})

	t.Run("ThreadOnACell", func(t *testing.T) {
		s.Login(t, "alice")
		s.Request(t, "POST", gistPath+"/comments", url.Values{
			"content":    {"On the title"},
			"file_name":  {"analysis.ipynb"},
			"commit_sha": {firstSha},
			"cell_id":    {"intro"},
		}, 302)
		all, err := gist.GetComments(db.AllComments)
		require.NoError(t, err)
		intro := all[len(all)-1]
		introID := strconv.FormatUint(uint64(intro.ID), 10)

		s.Login(t, "thomas")
		s.Request(t, "POST", gistPath+"/comments", url.Values{
			"content":   {"A reply on the title"},
			"parent_id": {introID},
		}, 302)
		require.Regexp(t, `(?s)data-cell-id="intro">\s*<div class="cell-thread-item">\s*<div id="thread-`+introID+`".*A reply on the title`, getBody(gistPath))

		resp := s.Request(t, "POST", commentPath(location[0], location[1], intro)+"/resolve", nil, 302)
		require.Equal(t, gistPath+"#thread-"+introID, resp.Header.Get("Location"))
		require.Contains(t, getBody(gistPath), `class="comment-resolved`)
		s.Request(t, "POST", commentPath(location[0], location[1], intro)+"/unresolve", nil, 302)
		require.NotContains(t, getBody(gistPath), `class="comment-resolved`)

		s.Request(t, "POST", commentPath(location[0], location[1], intro)+"/delete", nil, 302)
		requireNbComments(t, location[0], location[1], 1)
	})

	var onLine *db.GistComment
	t.Run("PlacedOnItsCellsLine", func(t *testing.T) {
		s.Login(t, "alice")
		s.Request(t, "POST", gistPath+"/comments", url.Values{
			"content":    {"Which draws?"},
			"file_name":  {"analysis.ipynb"},
			"commit_sha": {firstSha},
			"cell_id":    {"fit-1"},
			"line_start": {"1"},
			"line_end":   {"1"},
		}, 302)
		all, err := gist.GetComments(db.AllComments)
		require.NoError(t, err)
		onLine = all[len(all)-1]

		require.Regexp(t, onLineOne(onLine), threadsOn(getBody(gistPath), "fit-1"))
	})

	t.Run("PlacedAfterEditToAnotherCell", func(t *testing.T) {
		editNotebook(strings.Replace(notebook("model = fit()", true), "# Fit", "# Fitting", 1))

		require.Regexp(t, onLineOne(onLine), threadsOn(getBody(gistPath), "fit-1"))
	})

	t.Run("PlacedAfterEditToItsCell", func(t *testing.T) {
		editNotebook(notebook("model = fit(draws=2000)", true))

		body := getBody(gistPath)
		require.Regexp(t, placedOnFit(comments[0]), body)
		// the lines it was on changed, so the comment on them is outdated
		require.NotContains(t, body, `data-line-start="1"`)
		require.Regexp(t, `(?s)id="comment-`+strconv.FormatUint(uint64(onLine.ID), 10)+`".*analysis.ipynb · cell fit-1:1 @.*comment-outdated`, body)

		resp := s.Request(t, "GET", commentPath(location[0], location[1], onLine), nil, 302)
		require.Equal(t, gistPath+"#comment-"+strconv.FormatUint(uint64(onLine.ID), 10), resp.Header.Get("Location"))
	})

	t.Run("PermalinkGoesToItsCell", func(t *testing.T) {
		// more comments in the bottom list than the gist page shows
		for i := range 6 {
			postComment(t, s, location[0], location[1], fmt.Sprintf("On the whole gist %d", i), 302)
		}
		resp := s.Request(t, "GET", commentPath(location[0], location[1], comments[0]), nil, 302)
		require.Equal(t, gistPath+"#"+commentAnchor, resp.Header.Get("Location"))
	})

	t.Run("OutdatedAfterItsCellIsDeleted", func(t *testing.T) {
		editNotebook(notebook("", false))

		require.NotContains(t, getBody(gistPath), "cell-threads")
		// older than the last comments the gist page shows
		body := getBody(gistPath + "/comments")
		require.Contains(t, body, commentId)
		require.Contains(t, body, `class="comment-outdated`)
		require.Contains(t, body, ">model = fit()</pre>")

		// placed again at the revision it was made on, and so not in the
		// bottom list there
		body = getBody(gistPath + "/rev/" + firstSha)
		require.Regexp(t, placedOnFit(comments[0]), body)
		require.NotContains(t, body, "comment-outdated")
	})

	t.Run("UnknownCell", func(t *testing.T) {
		s.Login(t, "alice")
		resp := s.Request(t, "POST", gistPath+"/comments", url.Values{
			"content":    {"Nowhere"},
			"file_name":  {"analysis.ipynb"},
			"commit_sha": {firstSha},
			"cell_id":    {"gone"},
		}, 302)
		require.Equal(t, gistPath+"#comments", resp.Header.Get("Location"))
		var flashCookie string
		for _, cookie := range resp.Cookies() {
			if cookie.Name == "flash" {
				flashCookie = cookie.Name + "=" + cookie.Value
			}
		}
		require.Contains(t, getBodyWithCookie(t, s, gistPath, flashCookie), "The commented cell or lines do not exist in this notebook")
		requireNbComments(t, location[0], location[1], 8)
	})

	// htmx gets a new thread wrapped as the page wraps one on its cell
	t.Run("NewThreadPostedByHtmx", func(t *testing.T) {
		s.Login(t, "alice")
		// HEAD no longer has the cell, so the comments are on the first revision
		post := func(lines ...string) string {
			form := url.Values{
				"content":    {"By htmx"},
				"file_name":  {"analysis.ipynb"},
				"commit_sha": {firstSha},
				"cell_id":    {"fit-1"},
			}
			if len(lines) == 2 {
				form["line_start"], form["line_end"] = []string{lines[0]}, []string{lines[1]}
			}
			resp := s.RequestWithHeaders(t, "POST", gistPath+"/comments", form, 200, map[string]string{"HX-Request": "true"})
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			return string(body)
		}

		require.Regexp(t, `^\s*<div class="cell-thread-item">\s*<div id="thread-`, post())
		require.Regexp(t, `^\s*<div class="cell-thread-item" data-line-start="1" data-line-end="1">\s*<div id="thread-`, post("1", "1"))
	})
}

func TestNotebookWithManyCells(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	// more cells than SQLite takes query parameters
	cells := make([]string, 40000)
	for i := range cells {
		cells[i] = fmt.Sprintf(`{"id": "c%d", "cell_type": "code", "source": ""}`, i)
	}
	s.Register(t, "thomas")
	s.Login(t, "thomas")
	resp := s.Request(t, "POST", "/", url.Values{
		"title":   {"Test"},
		"name":    {"many.ipynb"},
		"content": {`{"cells": [` + strings.Join(cells, ",") + `], "metadata": {}, "nbformat": 4, "nbformat_minor": 5}`},
		"private": {"0"},
	}, 302)
	gistPath := resp.Header.Get("Location")
	location := strings.Split(strings.TrimPrefix(gistPath, "/"), "/")
	gist, err := db.GetGist(location[0], location[1])
	require.NoError(t, err)
	sha, err := gist.ResolveRevision("HEAD")
	require.NoError(t, err)

	s.Request(t, "POST", gistPath+"/comments", url.Values{
		"content":    {"On the last cell"},
		"file_name":  {"many.ipynb"},
		"commit_sha": {sha},
		"cell_id":    {"c39999"},
	}, 302)
	resp = s.Request(t, "GET", gistPath, nil, 200)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Contains(t, string(body), `data-cell-id="c39999"`)
	s.Request(t, "GET", gistPath+"/comments", nil, 200)
}
