package handlers

import (
	"errors"
	"slices"

	"github.com/thomiceli/opengist/internal/db"
	"github.com/thomiceli/opengist/internal/git"
	"github.com/thomiceli/opengist/internal/render"
)

// ErrInvalidLineAnchor is returned by ValidateLineAnchor for lines that the
// gist page does not show.
var ErrInvalidLineAnchor = errors.New("the commented lines do not exist in this file at this commit")

// ValidateLineAnchor returns ErrInvalidLineAnchor unless the anchor names the
// full sha of a commit in the gist's history, a file the gist page lists at that commit, and a
// range of the numbered lines the page shows for that file. The file is read
// the way the page reads it, so the page's file limit and truncation apply.
// Other errors come from git.
func ValidateLineAnchor(gist *db.Gist, anchor *db.LineAnchor) error {
	if anchor.LineStart == 0 || anchor.LineEnd < anchor.LineStart {
		return ErrInvalidLineAnchor
	}

	sha, err := gist.ResolveRevision(anchor.CommitSha)
	var notFound *git.RevisionNotFoundError
	if errors.As(err, &notFound) {
		return ErrInvalidLineAnchor
	} else if err != nil {
		return err
	}
	if sha != anchor.CommitSha {
		return ErrInvalidLineAnchor
	}
	inHistory, err := gist.IsInHistory(sha)
	if err != nil {
		return err
	}
	if !inHistory {
		return ErrInvalidLineAnchor
	}

	files, _, err := gist.Files(sha, true)
	if err != nil {
		return err
	}
	index := slices.IndexFunc(files, func(file *git.File) bool { return file.Filename == anchor.FileName })
	if index < 0 || anchor.LineEnd > uint(render.LineCount(files[index])) {
		return ErrInvalidLineAnchor
	}
	return nil
}
