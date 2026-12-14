package handlers

import (
	"errors"
	"slices"
	"strings"

	"github.com/thomiceli/opengist/internal/db"
	"github.com/thomiceli/opengist/internal/git"
	"github.com/thomiceli/opengist/internal/render"
)

// ErrInvalidLineAnchor is returned by AttachAnchor for lines that the gist
// page does not show.
var ErrInvalidLineAnchor = errors.New("the commented lines do not exist in this file at this commit")

// ErrInvalidCellAnchor is returned by AttachAnchor for a cell that the
// notebook does not have, or lines that the cell does not have.
var ErrInvalidCellAnchor = errors.New("the commented cell or lines do not exist in this notebook at this commit")

// maxExcerptBytes caps the text of the commented lines or cell that a comment
// keeps.
const maxExcerptBytes = 4096

// AttachAnchor attaches the comment to the lines, the notebook cell or the
// lines of a cell of anchor, with the blob hash of the file, the hash of the
// cell's source and the text of the lines or the source of the cell. The
// anchor must name the full sha of a commit in the gist's history and a file
// the gist page lists at that commit, read the way the page reads it, so the
// page's file limit and truncation apply. Lines of a file must be a range of
// the numbered lines the page shows for it, or else AttachAnchor returns
// ErrInvalidLineAnchor. A cell must be named by a valid nbformat id that a
// cell of the notebook has, and lines of it must be a range of the lines of a
// code cell, or else AttachAnchor returns ErrInvalidCellAnchor. Other errors
// come from git.
func AttachAnchor(gist *db.Gist, comment *db.GistComment, anchor *db.Anchor) error {
	if anchor.IsCell() {
		return attachCellAnchor(gist, comment, anchor)
	}
	return attachLineAnchor(gist, comment, anchor)
}

func attachLineAnchor(gist *db.Gist, comment *db.GistComment, anchor *db.Anchor) error {
	if anchor.LineStart == 0 || anchor.LineEnd < anchor.LineStart {
		return ErrInvalidLineAnchor
	}
	file, err := anchoredFile(gist, anchor, ErrInvalidLineAnchor)
	if err != nil {
		return err
	}
	if anchor.LineEnd > uint(render.LineCount(file)) {
		return ErrInvalidLineAnchor
	}

	comment.SetAnchor(*anchor)
	comment.SetAnchoredCode(file.Hash, excerpt(file.Content, anchor.LineStart, anchor.LineEnd))
	return nil
}

func attachCellAnchor(gist *db.Gist, comment *db.GistComment, anchor *db.Anchor) error {
	if !render.IsJupyter(anchor.FileName) || !render.IsValidCellID(anchor.CellID) || (anchor.LineStart == 0) != (anchor.LineEnd == 0) {
		return ErrInvalidCellAnchor
	}
	file, err := anchoredFile(gist, anchor, ErrInvalidCellAnchor)
	if err != nil {
		return err
	}
	cells, err := render.NotebookCells(file.Content)
	if err != nil {
		return ErrInvalidCellAnchor
	}
	index := slices.IndexFunc(cells, func(cell render.NotebookCell) bool { return cell.ID == anchor.CellID })
	if index < 0 {
		return ErrInvalidCellAnchor
	}
	cell := cells[index]
	lines := cell.Lines()
	if anchor.HasLines() {
		if cell.Type != "code" || anchor.LineEnd < anchor.LineStart || anchor.LineEnd > uint(len(lines)) {
			return ErrInvalidCellAnchor
		}
		lines = lines[anchor.LineStart-1 : anchor.LineEnd]
	}

	comment.SetAnchor(*anchor)
	comment.SetAnchoredCell(file.Hash, cell.SourceHash(), capExcerpt(strings.Join(lines, "\n")))
	return nil
}

// anchoredFile returns the file of anchor, or invalid unless the anchor names
// the full sha of a commit in the gist's history and a file the gist page
// lists at that commit.
func anchoredFile(gist *db.Gist, anchor *db.Anchor, invalid error) (*git.File, error) {
	sha, err := gist.ResolveRevision(anchor.CommitSha)
	var notFound *git.RevisionNotFoundError
	if errors.As(err, &notFound) {
		return nil, invalid
	} else if err != nil {
		return nil, err
	}
	if sha != anchor.CommitSha {
		return nil, invalid
	}
	inHistory, err := gist.IsInHistory(sha)
	if err != nil {
		return nil, err
	}
	if !inHistory {
		return nil, invalid
	}

	files, _, err := gist.Files(sha, true)
	if err != nil {
		return nil, err
	}
	index := slices.IndexFunc(files, func(file *git.File) bool { return file.Filename == anchor.FileName })
	if index < 0 {
		return nil, invalid
	}
	return files[index], nil
}

// lineBreaks turns every line break into "\n", as the highlighter does before
// it numbers the lines.
var lineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// excerpt returns lines lineStart to lineEnd of content as valid UTF-8, cut to
// maxExcerptBytes.
func excerpt(content string, lineStart uint, lineEnd uint) string {
	lines := strings.Split(lineBreaks.Replace(content), "\n")
	end := min(int(lineEnd), len(lines))
	start := min(int(lineStart)-1, end)
	return capExcerpt(strings.Join(lines[start:end], "\n"))
}

// capExcerpt returns text as valid UTF-8, cut to maxExcerptBytes.
func capExcerpt(text string) string {
	text = strings.ToValidUTF8(text, "\uFFFD")
	if len(text) <= maxExcerptBytes {
		return text
	}
	return strings.ToValidUTF8(text[:maxExcerptBytes], "")
}
