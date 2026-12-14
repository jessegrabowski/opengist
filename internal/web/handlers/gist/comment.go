package gist

import (
	"errors"
	"strconv"

	"github.com/thomiceli/opengist/internal/db"
	"github.com/thomiceli/opengist/internal/i18n"
	"github.com/thomiceli/opengist/internal/render"
	"github.com/thomiceli/opengist/internal/validator"
	"github.com/thomiceli/opengist/internal/web/context"
	"github.com/thomiceli/opengist/internal/web/handlers"
	"gorm.io/gorm"
)

const (
	// lastCommentsCount is how many of the latest comments the gist page shows
	lastCommentsCount = 5
	// commentsPerPage is the page size of the comments page, which lists them all
	commentsPerPage = 30
)

// Comments lists the comments of the gist's bottom list, oldest first,
// paginated: the comments on the whole gist, and the comments on lines or
// cells that are not placed inline at HEAD.
func Comments(ctx *context.Context) error {
	gist := ctx.GetData("gist").(*db.Gist)

	pageInt := handlers.GetPage(ctx)

	headFiles, err := revisionFiles(gist, "HEAD")
	if err != nil {
		return ctx.ErrorRes(500, "Error fetching files", err)
	}

	comments, err := gist.GetCommentsPage(db.UnplacedComments(headFiles), pageInt-1, commentsPerPage+1, commentsPerPage)
	if err != nil {
		return ctx.ErrorRes(500, "Error fetching comments", err)
	}
	threads, err := renderThreads(gist, comments)
	if err != nil {
		return ctx.ErrorRes(500, "Error fetching replies", err)
	}

	if err = handlers.Paginate(ctx, threads, pageInt, commentsPerPage, "comments", gist.User.Username+"/"+gist.Identifier()+"/comments", 1, nil); err != nil {
		return ctx.ErrorRes(404, ctx.Tr("error.page-not-found"), nil)
	}

	ctx.SetData("page", "comments")
	ctx.SetData("htmlTitle", ctx.TrH("gist.comments.for", gist.Title))
	ctx.SetData("revision", "HEAD")
	return ctx.Html("comments.html")
}

// CommentPermalink redirects to the comment, wherever it is shown.
func CommentPermalink(ctx *context.Context) error {
	gist := ctx.GetData("gist").(*db.Gist)

	comment, err := getComment(ctx, gist)
	if err != nil {
		return err
	}

	return redirectToComment(ctx, gist, comment)
}

// CreateComment posts a comment on the gist as the logged-in user.
func CreateComment(ctx *context.Context) error {
	gist := ctx.GetData("gist").(*db.Gist)

	dto, ok := bindComment(ctx, gist)
	if !ok {
		return ctx.RedirectTo(gistUrl(gist) + "#comments")
	}

	comment := &db.GistComment{
		GistID:  gist.ID,
		UserID:  ctx.User.ID,
		Content: dto.Content,
	}
	err := handlers.AttachComment(gist, comment, dto.Anchor(), dto.ParentID)
	if errors.Is(err, handlers.ErrInvalidLineAnchor) {
		ctx.AddFlash(ctx.Tr("validation.invalid-comment-lines"), "error")
		return ctx.RedirectTo(gistUrl(gist) + "#comments")
	} else if errors.Is(err, handlers.ErrInvalidCellAnchor) {
		ctx.AddFlash(ctx.Tr("validation.invalid-comment-cell"), "error")
		return ctx.RedirectTo(gistUrl(gist) + "#comments")
	} else if errors.Is(err, handlers.ErrInvalidReply) {
		ctx.AddFlash(ctx.Tr("validation.invalid-comment-reply"), "error")
		return ctx.RedirectTo(gistUrl(gist) + "#comments")
	} else if err != nil {
		return ctx.ErrorRes(500, "Error placing comment", err)
	}
	err = comment.Create()
	if errors.Is(err, db.ErrThreadGone) {
		ctx.AddFlash(ctx.Tr("validation.invalid-comment-reply"), "error")
		return ctx.RedirectTo(gistUrl(gist) + "#comments")
	} else if err != nil {
		return ctx.ErrorRes(500, "Error creating comment", err)
	}

	return redirectToComment(ctx, gist, comment)
}

// EditComment changes the content of a comment. Only its author can.
func EditComment(ctx *context.Context) error {
	gist := ctx.GetData("gist").(*db.Gist)

	comment, err := getComment(ctx, gist)
	if err != nil {
		return err
	}
	if !comment.CanEdit(ctx.User) {
		return ctx.ErrorRes(403, "You don't have permission to edit this comment", nil)
	}

	dto, ok := bindComment(ctx, gist)
	if !ok {
		return redirectToComment(ctx, gist, comment)
	}

	comment.Content = dto.Content
	if err = comment.Update(); err != nil {
		return ctx.ErrorRes(500, "Error updating comment", err)
	}

	return redirectToComment(ctx, gist, comment)
}

// ResolveComment resolves the thread a comment on lines or a cell roots. Any
// logged-in user can.
func ResolveComment(ctx *context.Context) error {
	return setResolved(ctx, true)
}

// UnresolveComment reopens the thread a comment on lines or a cell roots. Any
// logged-in user can.
func UnresolveComment(ctx *context.Context) error {
	return setResolved(ctx, false)
}

// setResolved resolves or reopens the thread rooted by the comment of the :id
// route param, and redirects to it.
func setResolved(ctx *context.Context, resolved bool) error {
	gist := ctx.GetData("gist").(*db.Gist)

	comment, err := getComment(ctx, gist)
	if err != nil {
		return err
	}
	if !comment.IsThreadRoot() {
		ctx.AddFlash(ctx.Tr("validation.invalid-comment-resolve"), "error")
		return redirectToComment(ctx, gist, comment)
	}

	if err = comment.SetResolved(resolved); err != nil {
		return ctx.ErrorRes(500, "Error resolving comment", err)
	}
	return redirectToComment(ctx, gist, comment)
}

// DeleteComment removes a comment, with its replies. Its author, the gist
// owner and admins can.
func DeleteComment(ctx *context.Context) error {
	gist := ctx.GetData("gist").(*db.Gist)

	comment, err := getComment(ctx, gist)
	if err != nil {
		return err
	}
	if !comment.CanDelete(ctx.User, gist) {
		return ctx.ErrorRes(403, "You don't have permission to delete this comment", nil)
	}

	// Located before deleting it, to go back to where it was shown
	root, err := threadRoot(gist, comment)
	if err != nil {
		return ctx.ErrorRes(500, "Error locating comment", err)
	}
	page, err := commentPage(gist, root)
	if err != nil {
		return ctx.ErrorRes(500, "Error locating comment", err)
	}

	if err = comment.Delete(); err != nil {
		return ctx.ErrorRes(500, "Error deleting comment", err)
	}

	ctx.AddFlash(ctx.Tr("flash.gist.comment-deleted"), "success")
	if page == 0 {
		return ctx.RedirectTo(gistUrl(gist) + "#comments")
	}
	return ctx.RedirectTo(commentsPageUrl(gist, page))
}

// bindComment binds and validates the comment form. On a validation error, it
// adds the error as a flash message and returns false.
func bindComment(ctx *context.Context, gist *db.Gist) (*db.GistCommentDTO, bool) {
	dto := new(db.GistCommentDTO)
	if err := ctx.Bind(dto); err != nil {
		ctx.AddFlash(ctx.Tr("error.cannot-bind-data"), "error")
		return nil, false
	}
	dto.Normalize()
	if err := ctx.Validate(dto); err != nil {
		ctx.AddFlash(validator.ValidationMessages(&err, ctx.GetData("locale").(*i18n.Locale)), "error")
		return nil, false
	}
	return dto, true
}

// getComment loads the comment from the :id route param. It is looked up
// within the gist so that a comment can't be reached through another gist.
func getComment(ctx *context.Context, gist *db.Gist) (*db.GistComment, error) {
	commentId, err := strconv.Atoi(ctx.Param("id"))
	if err != nil {
		return nil, ctx.NotFound("Comment not found")
	}

	comment, err := db.GetGistComment(gist.ID, uint(commentId))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ctx.NotFound("Comment not found")
	} else if err != nil {
		return nil, ctx.ErrorRes(500, "Error fetching comment", err)
	}
	return comment, nil
}

// redirectToComment redirects to the comment on the gist page if it is one of
// the last comments shown there, or else on the page of the comments page
// listing it. A comment of a resolved thread is hidden in it, so the redirect
// goes to the thread instead.
func redirectToComment(ctx *context.Context, gist *db.Gist, comment *db.GistComment) error {
	root, err := threadRoot(gist, comment)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ctx.NotFound("Comment not found")
	} else if err != nil {
		return ctx.ErrorRes(500, "Error locating comment", err)
	}
	page, err := commentPage(gist, root)
	if err != nil {
		return ctx.ErrorRes(500, "Error locating comment", err)
	}

	anchor := "#comment-" + strconv.FormatUint(uint64(comment.ID), 10)
	if root.IsResolved() {
		anchor = "#thread-" + strconv.FormatUint(uint64(root.ID), 10)
	}
	if page == 0 {
		return ctx.RedirectTo(gistUrl(gist) + anchor)
	}
	return ctx.RedirectTo(commentsPageUrl(gist, page) + anchor)
}

// threadRoot returns the comment a reply replies to, which it is shown with,
// or the comment itself when it is not a reply.
func threadRoot(gist *db.Gist, comment *db.GistComment) (*db.GistComment, error) {
	if comment.ParentID == nil {
		return comment, nil
	}
	return db.GetGistComment(gist.ID, *comment.ParentID)
}

// commentPage returns the page of the comments page listing the comment, or 0
// if the gist page shows it: inline at HEAD, or as one of the last comments.
// The comment is not a reply.
func commentPage(gist *db.Gist, comment *db.GistComment) (int, error) {
	headFiles, err := revisionFiles(gist, "HEAD")
	if err != nil {
		return 0, err
	}
	if comment.IsPlacedAt(headFiles) {
		return 0, nil
	}

	bottomList := db.UnplacedComments(headFiles)
	position, err := comment.Position(bottomList)
	if err != nil {
		return 0, err
	}
	total, err := gist.CountComments(bottomList)
	if err != nil {
		return 0, err
	}
	if total-position <= lastCommentsCount {
		return 0, nil
	}
	return int(position)/commentsPerPage + 1, nil
}

// renderThreads renders the comments, with the replies to those that root a
// thread.
func renderThreads(gist *db.Gist, comments []*db.GistComment) ([]*render.RenderedComment, error) {
	var rootIDs []uint
	for _, comment := range comments {
		if comment.IsThreadRoot() {
			rootIDs = append(rootIDs, comment.ID)
		}
	}
	replies, err := gist.GetReplies(rootIDs)
	if err != nil {
		return nil, err
	}

	threads := render.RenderComments(comments)
	for _, thread := range threads {
		thread.Replies = render.RenderComments(replies[thread.ID])
	}
	return threads, nil
}

func gistUrl(gist *db.Gist) string {
	return "/" + gist.User.Username + "/" + gist.Identifier()
}

func commentsPageUrl(gist *db.Gist, page int) string {
	return gistUrl(gist) + "/comments?page=" + strconv.Itoa(page)
}
