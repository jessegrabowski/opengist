package handlers

import (
	"errors"

	"github.com/thomiceli/opengist/internal/db"
	"gorm.io/gorm"
)

// ErrInvalidReply is returned by AttachComment for a reply to a comment that
// does not root a thread of the gist, or a reply that also names lines.
var ErrInvalidReply = errors.New("replies can only be posted to a comment on lines or a cell of this gist that is not itself a reply")

// AttachComment attaches the comment to the lines or the cell of anchor, or to
// the thread of the comment parentID replies to. A comment given neither stays
// on the whole gist. It returns ErrInvalidLineAnchor, ErrInvalidCellAnchor or
// ErrInvalidReply when the comment can't be attached there. Other errors come
// from git or the database.
func AttachComment(gist *db.Gist, comment *db.GistComment, anchor *db.Anchor, parentID uint) error {
	switch {
	case anchor != nil && parentID != 0:
		return ErrInvalidReply
	case anchor != nil:
		return AttachAnchor(gist, comment, anchor)
	case parentID != 0:
		return attachReply(gist, comment, parentID)
	}
	return nil
}

func attachReply(gist *db.Gist, comment *db.GistComment, parentID uint) error {
	parent, err := db.GetGistComment(gist.ID, parentID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrInvalidReply
	} else if err != nil {
		return err
	}
	if !parent.IsThreadRoot() {
		return ErrInvalidReply
	}

	comment.ParentID = &parent.ID
	return nil
}
