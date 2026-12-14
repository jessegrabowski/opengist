package db

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GistComment is a Markdown comment left by a user on a gist. Comments are
// stored in the database only, not in the gist's git repository, and are
// removed along with their gist or their author. A comment either has
// FileName and CommitSha, anchoring it to a file at a commit, or neither. An
// anchored comment is on a range of lines of the file, LineStart to LineEnd,
// on the cell CellID of a notebook, or on lines LineStart to LineEnd of that
// cell. It also keeps the file's BlobHash, the CellHash of the cell's source,
// and an Excerpt of the commented lines or cell at that commit, which stay
// readable after the commit is gone. An anchored comment that is not a
// reply roots a thread: other comments reply to it through ParentID, and it
// can be resolved. Replies have no anchor of their own.
type GistComment struct {
	ID         uint `gorm:"primaryKey"`
	GistID     uint `gorm:"index"`
	UserID     uint `gorm:"index"`
	User       User `validate:"-"`
	Content    string
	FileName   *string
	CommitSha  *string
	LineStart  *uint
	LineEnd    *uint
	CellID     *string
	CellHash   *string
	BlobHash   *string
	Excerpt    *string
	ParentID   *uint `gorm:"index"`
	ResolvedAt *int64
	CreatedAt  int64
	UpdatedAt  int64
}

// Anchor is the part of a file at a commit that a comment can be attached to:
// a range of lines, LineStart to LineEnd, the notebook cell CellID, or a range
// of lines of that cell.
type Anchor struct {
	FileName  string
	CommitSha string
	LineStart uint
	LineEnd   uint
	CellID    string
}

// IsCell reports whether the anchor is a notebook cell or lines of one.
func (anchor Anchor) IsCell() bool {
	return anchor.CellID != ""
}

// HasLines reports whether the anchor is a range of lines, of a file or of a
// cell.
func (anchor Anchor) HasLines() bool {
	return anchor.LineStart != 0
}

// ShortSha returns the first 7 characters of the commit sha.
func (anchor Anchor) ShortSha() string {
	if len(anchor.CommitSha) < 7 {
		return anchor.CommitSha
	}
	return anchor.CommitSha[:7]
}

// Anchor returns the lines, the cell or the lines of a cell the comment is
// attached to, or nil for a comment on the whole gist.
func (comment *GistComment) Anchor() *Anchor {
	if comment.FileName == nil || comment.CommitSha == nil || (comment.LineStart == nil) != (comment.LineEnd == nil) {
		return nil
	}
	if comment.CellID == nil && comment.LineStart == nil {
		return nil
	}
	anchor := &Anchor{FileName: *comment.FileName, CommitSha: *comment.CommitSha}
	if comment.CellID != nil {
		anchor.CellID = *comment.CellID
	}
	if comment.LineStart != nil {
		anchor.LineStart = *comment.LineStart
		anchor.LineEnd = *comment.LineEnd
	}
	return anchor
}

// SetAnchor attaches the comment to the lines, the cell or the lines of a cell
// of anchor.
func (comment *GistComment) SetAnchor(anchor Anchor) {
	comment.FileName = &anchor.FileName
	comment.CommitSha = &anchor.CommitSha
	comment.LineStart, comment.LineEnd, comment.CellID, comment.CellHash = nil, nil, nil, nil
	if anchor.IsCell() {
		comment.CellID = &anchor.CellID
	}
	if anchor.HasLines() || !anchor.IsCell() {
		comment.LineStart = &anchor.LineStart
		comment.LineEnd = &anchor.LineEnd
	}
}

// SetAnchoredCode keeps the blob hash of the commented file and the text of
// the commented lines.
func (comment *GistComment) SetAnchoredCode(blobHash string, excerpt string) {
	comment.BlobHash = &blobHash
	comment.Excerpt = &excerpt
}

// SetAnchoredCell keeps the blob hash of the commented notebook, the hash of
// the source of the commented cell, and the text of the cell or of its
// commented lines.
func (comment *GistComment) SetAnchoredCell(blobHash string, cellHash string, excerpt string) {
	comment.SetAnchoredCode(blobHash, excerpt)
	comment.CellHash = &cellHash
}

// IsThreadRoot reports whether the comment roots a thread that can be replied
// to and resolved: a comment on lines or a cell that is not a reply.
func (comment *GistComment) IsThreadRoot() bool {
	return comment.ParentID == nil && comment.Anchor() != nil
}

// IsResolved reports whether the thread the comment roots is resolved.
func (comment *GistComment) IsResolved() bool {
	return comment.ResolvedAt != nil
}

// SetResolved resolves or reopens the thread the comment roots. It does not
// mark the comment as edited.
func (comment *GistComment) SetResolved(resolved bool) error {
	comment.ResolvedAt = nil
	if resolved {
		now := time.Now().Unix()
		comment.ResolvedAt = &now
	}
	return db.Model(comment).UpdateColumn("resolved_at", comment.ResolvedAt).Error
}

// GetReplies returns the replies to the comments rootIDs posted on the gist,
// oldest first, with their author preloaded, keyed by the comment they reply
// to.
func (gist *Gist) GetReplies(rootIDs []uint) (map[uint][]*GistComment, error) {
	replies := map[uint][]*GistComment{}
	if len(rootIDs) == 0 {
		return replies, nil
	}

	var comments []*GistComment
	err := db.Preload("User").
		Where("gist_id = ? AND parent_id IN ?", gist.ID, rootIDs).
		Order("created_at asc, id asc").
		Find(&comments).Error
	for _, comment := range comments {
		replies[*comment.ParentID] = append(replies[*comment.ParentID], comment)
	}
	return replies, err
}

// CommentedCellIDs returns the ids of the notebook cells that comments of the
// gist are on.
func (gist *Gist) CommentedCellIDs() (map[string]bool, error) {
	var ids []string
	err := db.Model(&GistComment{}).
		Where("gist_id = ? AND cell_id IS NOT NULL", gist.ID).
		Distinct().
		Pluck("cell_id", &ids).Error
	commented := make(map[string]bool, len(ids))
	for _, id := range ids {
		commented[id] = true
	}
	return commented, err
}

// GetComments returns every comment in scope posted on the gist, oldest
// first, with their author preloaded.
func (gist *Gist) GetComments(scope CommentScope) ([]*GistComment, error) {
	var comments []*GistComment
	err := scope(db.Preload("User")).
		Where("gist_id = ?", gist.ID).
		Order("created_at asc, id asc").
		Find(&comments).Error
	return comments, err
}

// CommentScope selects which of a gist's comments a query returns.
type CommentScope func(query *gorm.DB) *gorm.DB

// AllComments selects every comment.
func AllComments(query *gorm.DB) *gorm.DB {
	return query
}

// RevisionFiles is what the files of a revision offer to place comments on:
// BlobHashes maps the name of each file to its blob hash, and Cells the name
// of each notebook to the hash of the source of each of its cells, or of
// those a comment is on, by cell id.
type RevisionFiles struct {
	BlobHashes map[string]string
	Cells      map[string]map[string]string
}

// PlacedComments selects the comments placed inline at the revision of files:
// the comments on lines of a file that has, at that revision, the blob hash
// the comment was made on, the comments on a cell that the notebook still has,
// and the comments on lines of a cell whose source is unchanged.
func PlacedComments(files RevisionFiles) CommentScope {
	return func(query *gorm.DB) *gorm.DB {
		condition, args := placedCondition(files)
		return query.Where(condition, args...)
	}
}

// UnplacedComments selects the comments on the whole gist and the anchored
// comments placed at none of the revisions of filesByRevision, as in
// PlacedComments. Replies are left out: they are shown with their thread.
func UnplacedComments(filesByRevision ...RevisionFiles) CommentScope {
	return func(query *gorm.DB) *gorm.DB {
		query = query.Where("parent_id IS NULL")
		for _, files := range filesByRevision {
			condition, args := placedCondition(files)
			query = query.Where("(file_name IS NULL OR blob_hash IS NULL OR NOT "+condition+")", args...)
		}
		return query
	}
}

// IsPlacedAt reports whether the comment is placed inline at the revision of
// files, as in PlacedComments.
func (comment *GistComment) IsPlacedAt(files RevisionFiles) bool {
	if comment.FileName == nil {
		return false
	}
	if comment.CellID != nil {
		cellHash, ok := files.Cells[*comment.FileName][*comment.CellID]
		if comment.LineStart == nil {
			return ok
		}
		return ok && comment.CellHash != nil && cellHash == *comment.CellHash
	}
	if comment.BlobHash == nil {
		return false
	}
	blobHash, ok := files.BlobHashes[*comment.FileName]
	return ok && blobHash == *comment.BlobHash
}

// placedCondition returns a SQL condition, and its arguments, that holds for
// a comment placed at the revision of files, as in PlacedComments.
func placedCondition(files RevisionFiles) (string, []interface{}) {
	var alternatives []string
	var args []interface{}
	for _, fileName := range slices.Sorted(maps.Keys(files.BlobHashes)) {
		alternatives = append(alternatives, "(cell_id IS NULL AND file_name = ? AND blob_hash = ?)")
		args = append(args, fileName, files.BlobHashes[fileName])
	}
	for _, fileName := range slices.Sorted(maps.Keys(files.Cells)) {
		cellHashes := files.Cells[fileName]
		if len(cellHashes) == 0 {
			continue
		}
		cellIDs := slices.Sorted(maps.Keys(cellHashes))
		alternatives = append(alternatives, "(cell_id IS NOT NULL AND line_start IS NULL AND file_name = ? AND cell_id IN ?)")
		args = append(args, fileName, cellIDs)
		for _, cellID := range cellIDs {
			alternatives = append(alternatives, "(cell_id IS NOT NULL AND line_start IS NOT NULL AND file_name = ? AND cell_id = ? AND cell_hash = ?)")
			args = append(args, fileName, cellID, cellHashes[cellID])
		}
	}
	if len(alternatives) == 0 {
		return "(1 = 0)", nil
	}
	return "(" + strings.Join(alternatives, " OR ") + ")", args
}

// GetCommentsPage returns a page of the gist's comments in scope, oldest
// first. `offset` is the page index (0-based); `limit` caps the returned slice
// (pass perPage+1 for the peek-next sentinel) and `perPage` is the page size
// used for the offset arithmetic.
func (gist *Gist) GetCommentsPage(scope CommentScope, offset int, limit int, perPage int) ([]*GistComment, error) {
	var comments []*GistComment
	err := scope(db.Preload("User")).
		Where("gist_id = ?", gist.ID).
		Order("created_at asc, id asc").
		Limit(limit).
		Offset(offset * perPage).
		Find(&comments).Error
	return comments, err
}

// GetLastComments returns the last n comments in scope posted on the gist,
// oldest first, with their author preloaded.
func (gist *Gist) GetLastComments(scope CommentScope, n int) ([]*GistComment, error) {
	var comments []*GistComment
	err := scope(db.Preload("User")).
		Where("gist_id = ?", gist.ID).
		Order("created_at desc, id desc").
		Limit(n).
		Find(&comments).Error
	slices.Reverse(comments)
	return comments, err
}

func (gist *Gist) CountComments(scope CommentScope) (int64, error) {
	var count int64
	err := scope(db.Model(&GistComment{})).Where("gist_id = ?", gist.ID).Count(&count).Error
	return count, err
}

// Position returns how many comments in scope were posted on the gist before
// this one, in the same oldest first order as GetCommentsPage.
func (comment *GistComment) Position(scope CommentScope) (int64, error) {
	var count int64
	err := scope(db.Model(&GistComment{})).
		Where("gist_id = ? AND (created_at < ? OR (created_at = ? AND id < ?))",
			comment.GistID, comment.CreatedAt, comment.CreatedAt, comment.ID).
		Count(&count).Error
	return count, err
}

// GetGistComment returns the comment commentID if it belongs to the gist
// gistID, with its author preloaded.
func GetGistComment(gistID uint, commentID uint) (*GistComment, error) {
	comment := new(GistComment)
	err := db.Preload("User").
		Where("id = ? AND gist_id = ?", commentID, gistID).
		First(&comment).Error
	return comment, err
}

// ErrThreadGone is returned by Create for a reply whose thread was deleted
// before the reply was inserted.
var ErrThreadGone = errors.New("the comment replied to no longer exists")

// Create inserts the comment and increments the gist's comment counter. A
// reply is inserted only while the comment it replies to still roots a
// thread of the gist, or else Create returns ErrThreadGone.
func (comment *GistComment) Create() error {
	// Same instant for both, so a fresh comment is never reported as edited
	now := time.Now().Unix()
	comment.CreatedAt = now
	comment.UpdatedAt = now

	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit(clause.Associations).Create(comment).Error; err != nil {
			return err
		}
		if comment.ParentID != nil {
			var roots int64
			err := tx.Model(&GistComment{}).
				Where("id = ? AND gist_id = ? AND parent_id IS NULL", *comment.ParentID, comment.GistID).
				Count(&roots).Error
			if err != nil {
				return err
			}
			if roots == 0 {
				return ErrThreadGone
			}
		}
		return tx.Model(&Gist{}).
			Where("id = ?", comment.GistID).
			UpdateColumn("nb_comments", gorm.Expr("nb_comments + 1")).Error
	})
}

// Update saves the comment's content, bumping its UpdatedAt.
func (comment *GistComment) Update() error {
	return db.Model(comment).Update("content", comment.Content).Error
}

// Delete removes the comment, and the replies to it, and decrements the gist's
// comment counter by as many.
func (comment *GistComment) Delete() error {
	return db.Transaction(func(tx *gorm.DB) error {
		res := tx.Where("id = ? OR parent_id = ?", comment.ID, comment.ID).Delete(&GistComment{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			// Already deleted by a concurrent request, which decremented the counter
			return nil
		}
		return tx.Model(&Gist{}).
			Where("id = ?", comment.GistID).
			UpdateColumn("nb_comments", gorm.Expr("nb_comments - ?", res.RowsAffected)).Error
	})
}

// IsEdited reports whether the comment content was changed after posting.
func (comment *GistComment) IsEdited() bool {
	return comment.UpdatedAt > comment.CreatedAt
}

// CanEdit reports whether user may change the comment: only its author can.
func (comment *GistComment) CanEdit(user *User) bool {
	return user != nil && comment.UserID == user.ID
}

// CanDelete reports whether user may delete the comment: its author, the
// owner of the gist it was posted on, or an admin.
func (comment *GistComment) CanDelete(user *User, gist *Gist) bool {
	return user != nil && (comment.UserID == user.ID || gist.UserID == user.ID || user.IsAdmin)
}

// -- DTO -- //

type GistCommentDTO struct {
	Content   string `validate:"required,max=3000" form:"content"`
	FileName  string `form:"file_name"`
	CommitSha string `form:"commit_sha"`
	LineStart uint   `form:"line_start"`
	LineEnd   uint   `form:"line_end"`
	CellID    string `form:"cell_id"`
	ParentID  uint   `form:"parent_id"`
}

// Anchor returns the lines or the cell the comment is posted on, or nil when
// none of the anchor fields is set. An anchor with only some of its fields
// set is returned too, for validation to refuse.
func (dto *GistCommentDTO) Anchor() *Anchor {
	if dto.FileName == "" && dto.CommitSha == "" && dto.LineStart == 0 && dto.LineEnd == 0 && dto.CellID == "" {
		return nil
	}
	return &Anchor{
		FileName:  dto.FileName,
		CommitSha: dto.CommitSha,
		LineStart: dto.LineStart,
		LineEnd:   dto.LineEnd,
		CellID:    dto.CellID,
	}
}

// Normalize converts CRLF line endings (sent by browser textareas) to LF and
// trims leading blank lines and trailing whitespace, which don't change the
// rendered Markdown. Content made only of whitespace ends up empty, so that it
// fails the required rule.
func (dto *GistCommentDTO) Normalize() {
	content := strings.ReplaceAll(dto.Content, "\r\n", "\n")
	content = strings.TrimRight(content, " \t\r\n")
	content = strings.TrimLeft(content, "\n")
	if strings.TrimSpace(content) == "" {
		content = ""
	}
	dto.Content = content
}
