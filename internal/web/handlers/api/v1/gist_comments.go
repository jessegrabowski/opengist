package v1

import (
	"errors"
	"strconv"

	"gorm.io/gorm"

	"github.com/thomiceli/opengist/internal/db"
	"github.com/thomiceli/opengist/internal/web/context"
	"github.com/thomiceli/opengist/internal/web/handlers"
	"github.com/thomiceli/opengist/internal/web/handlers/api/v1/types"
)

// ListComments handles GET /api/gists/:uuid/comments.
// Returns the comments posted on the gist, oldest first. Same visibility
// rules as /:uuid - public/unlisted readable by anyone, private only
// resolves for its owner with a gist:read token. Supports `page` and
// `per_page` (default 30, capped at 100); pagination is signaled via the
// Link header.
func ListComments(ctx *context.Context) error {
	g, err := lookupGistByUUID(ctx, ctx.Param("uuid"))
	if err != nil {
		return ctx.ErrorJson(404, "Gist not found", nil)
	}

	page := parsePage(ctx)
	perPage := parsePerPage(ctx)

	// perPage+1 is the peek-next sentinel for the Link header.
	comments, err := g.GetCommentsPage(db.AllComments, page-1, perPage+1, perPage)
	if err != nil {
		return ctx.ErrorJson(500, "failed to list comments", err)
	}
	hasMore := len(comments) > perPage
	if hasMore {
		comments = comments[:perPage]
	}

	total, err := g.CountComments(db.AllComments)
	if err != nil {
		return ctx.ErrorJson(500, "failed to count comments", err)
	}

	baseURL := apiBaseURL(ctx)
	out := make([]types.GistComment, 0, len(comments))
	for _, c := range comments {
		out = append(out, c.ToAPI(baseURL, g))
	}

	writePaginationHeaders(ctx, baseURL, page, perPage, hasMore, &total)
	return ctx.JSON(200, out)
}

// GetComment handles GET /api/gists/:uuid/comments/:id.
// Same visibility rules as ListComments. A comment id that doesn't belong to
// the gist is a 404.
func GetComment(ctx *context.Context) error {
	g, err := lookupGistByUUID(ctx, ctx.Param("uuid"))
	if err != nil {
		return ctx.ErrorJson(404, "Gist not found", nil)
	}
	c, err := lookupComment(ctx, g)
	if err != nil {
		return err
	}
	return ctx.JSON(200, c.ToAPI(apiBaseURL(ctx), g))
}

// CreateComment handles POST /api/gists/:uuid/comments.
// Posts a comment as the authenticated caller on any gist they can see.
// Body: {"body": "<markdown>"}, plus `path`, `commit_id`, `line` and an
// optional `start_line` to attach it to lines of a file, `path`, `commit_id`
// and `cell_id`, with `line` and `start_line` for lines of it, to attach it to
// a notebook cell, or `in_reply_to_id` to reply. Returns 201 with the comment
// and a `Location` header; an empty or too long body, lines the gist page does
// not show, an unknown cell or lines it lacks, or an invalid reply → 422, an
// archived gist → 403.
func CreateComment(ctx *context.Context) error {
	g, err := lookupGistByUUID(ctx, ctx.Param("uuid"))
	if err != nil {
		return ctx.ErrorJson(404, "Gist not found", nil)
	}
	if g.Archived {
		return ctx.ErrorJson(403, "This gist is archived and is read-only", nil)
	}

	req, err := bindCommentInput(ctx)
	if err != nil {
		return err
	}
	dto, err := validateCommentInput(ctx, req)
	if err != nil {
		return err
	}

	c := &db.GistComment{
		GistID:  g.ID,
		UserID:  ctx.User.ID,
		Content: dto.Content,
	}
	err = handlers.AttachComment(g, c, dto.Anchor(), dto.ParentID)
	if errors.Is(err, handlers.ErrInvalidLineAnchor) || errors.Is(err, handlers.ErrInvalidCellAnchor) || errors.Is(err, handlers.ErrInvalidReply) {
		return ctx.ErrorJson(422, err.Error(), nil)
	} else if err != nil {
		return ctx.ErrorJson(500, "failed to place comment", err)
	}
	err = c.Create()
	if errors.Is(err, db.ErrThreadGone) {
		return ctx.ErrorJson(422, err.Error(), nil)
	} else if err != nil {
		return ctx.ErrorJson(500, "failed to create comment", err)
	}
	c.User = *ctx.User

	baseURL := apiBaseURL(ctx)
	resp := c.ToAPI(baseURL, g)
	ctx.Response().Header().Set("Location", resp.URL)
	return ctx.JSON(201, resp)
}

// UpdateComment handles PATCH /api/gists/:uuid/comments/:id.
// Replaces the comment's body, and resolves or reopens the thread it roots
// when `resolved` is sent. The lines it is attached to and the comment it
// replies to cannot change, so those fields in the request are ignored. Only
// the comment's author can change its body (403 otherwise, the comment being
// visible), and any caller can resolve. An archived gist → 403, an empty or
// too long body → 422, neither `body` nor `resolved` → 422, `resolved` on a
// comment that does not root a thread → 422.
func UpdateComment(ctx *context.Context) error {
	g, err := lookupGistByUUID(ctx, ctx.Param("uuid"))
	if err != nil {
		return ctx.ErrorJson(404, "Gist not found", nil)
	}
	c, err := lookupComment(ctx, g)
	if err != nil {
		return err
	}

	req, err := bindCommentInput(ctx)
	if err != nil {
		return err
	}
	editsBody := req.Body != nil || req.Resolved == nil
	if editsBody && !c.CanEdit(ctx.User) {
		return ctx.ErrorJson(403, "You are not the author of this comment", nil)
	}
	if g.Archived {
		return ctx.ErrorJson(403, "This gist is archived and is read-only", nil)
	}
	if req.Resolved != nil && !c.IsThreadRoot() {
		return ctx.ErrorJson(422, "Only comments on lines or a cell that are not replies can be resolved", nil)
	}

	if editsBody {
		dto, err := validateCommentInput(ctx, req)
		if err != nil {
			return err
		}
		c.Content = dto.Content
		if err := c.Update(); err != nil {
			return ctx.ErrorJson(500, "failed to update comment", err)
		}
	}
	if req.Resolved != nil {
		if err := c.SetResolved(*req.Resolved); err != nil {
			return ctx.ErrorJson(500, "failed to resolve comment", err)
		}
	}
	return ctx.JSON(200, c.ToAPI(apiBaseURL(ctx), g))
}

// DeleteComment handles DELETE /api/gists/:uuid/comments/:id.
// The comment's author, the gist's owner and admins can delete it, archived
// gist or not (403 for anyone else). Returns 204 No Content.
func DeleteComment(ctx *context.Context) error {
	g, err := lookupGistByUUID(ctx, ctx.Param("uuid"))
	if err != nil {
		return ctx.ErrorJson(404, "Gist not found", nil)
	}
	c, err := lookupComment(ctx, g)
	if err != nil {
		return err
	}
	if !c.CanDelete(ctx.User, g) {
		return ctx.ErrorJson(403, "You are not allowed to delete this comment", nil)
	}

	if err := c.Delete(); err != nil {
		return ctx.ErrorJson(500, "failed to delete comment", err)
	}
	return ctx.NoContent(204)
}

// lookupComment fetches the comment from the :id route param, scoped to the
// gist g. Returns an HTTP-ready error envelope (404 for a malformed id or a
// comment of another gist).
func lookupComment(ctx *context.Context, g *db.Gist) (*db.GistComment, error) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 0)
	if err != nil {
		return nil, ctx.ErrorJson(404, "Comment not found", nil)
	}
	c, err := db.GetGistComment(g.ID, uint(id))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ctx.ErrorJson(404, "Comment not found", nil)
	} else if err != nil {
		return nil, ctx.ErrorJson(500, "failed to fetch comment", err)
	}
	return c, nil
}

// bindCommentInput binds the JSON body. Returns an HTTP-ready error envelope
// on failure (422).
func bindCommentInput(ctx *context.Context) (*types.GistCommentInput, error) {
	var req types.GistCommentInput
	if err := ctx.Bind(&req); err != nil {
		return nil, ctx.ErrorJson(422, "could not bind data", nil)
	}
	return &req, nil
}

// validateCommentInput runs the request through the same normalization and
// validation as the web form. Returns an HTTP-ready error envelope on failure
// (422).
func validateCommentInput(ctx *context.Context, req *types.GistCommentInput) (*db.GistCommentDTO, error) {
	dto := &db.GistCommentDTO{
		FileName:  req.Path,
		CommitSha: req.CommitID,
		LineStart: req.Line,
		LineEnd:   req.Line,
		CellID:    req.CellID,
		ParentID:  req.InReplyToID,
	}
	if req.Body != nil {
		dto.Content = *req.Body
	}
	if req.StartLine != nil {
		dto.LineStart = *req.StartLine
	}
	dto.Normalize()
	if err := ctx.Validate(dto); err != nil {
		return nil, ctx.ErrorJson(422, err.Error(), nil)
	}
	return dto, nil
}
