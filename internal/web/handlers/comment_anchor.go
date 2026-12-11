package handlers

import (
	"errors"
	"slices"
	"strings"

	"github.com/thomiceli/opengist/internal/db"
	"github.com/thomiceli/opengist/internal/git"
	"github.com/thomiceli/opengist/internal/render"
)

// ErrInvalidLineAnchor is returned by AttachLineAnchor for lines that the
// gist page does not show.
var ErrInvalidLineAnchor = errors.New("the commented lines do not exist in this file at this commit")

// maxExcerptBytes caps the text of the commented lines that a comment keeps.
const maxExcerptBytes = 4096

// AttachLineAnchor attaches the comment to the lines of anchor, with the
// blob hash of the file and the text of the lines. It returns
// ErrInvalidLineAnchor unless the anchor names the full sha of a commit in the
// gist's history, a file the gist page lists at that commit, and a range of
// the numbered lines the page shows for that file. The file is read the way
// the page reads it, so the page's file limit and truncation apply. Other
// errors come from git.
func AttachLineAnchor(gist *db.Gist, comment *db.GistComment, anchor *db.LineAnchor) error {
	file, err := anchoredFile(gist, anchor)
	if err != nil {
		return err
	}

	comment.SetLineAnchor(*anchor)
	comment.SetAnchoredCode(file.Hash, excerpt(file.Content, anchor.LineStart, anchor.LineEnd))
	return nil
}

func anchoredFile(gist *db.Gist, anchor *db.LineAnchor) (*git.File, error) {
	if anchor.LineStart == 0 || anchor.LineEnd < anchor.LineStart {
		return nil, ErrInvalidLineAnchor
	}

	sha, err := gist.ResolveRevision(anchor.CommitSha)
	var notFound *git.RevisionNotFoundError
	if errors.As(err, &notFound) {
		return nil, ErrInvalidLineAnchor
	} else if err != nil {
		return nil, err
	}
	if sha != anchor.CommitSha {
		return nil, ErrInvalidLineAnchor
	}
	inHistory, err := gist.IsInHistory(sha)
	if err != nil {
		return nil, err
	}
	if !inHistory {
		return nil, ErrInvalidLineAnchor
	}

	files, _, err := gist.Files(sha, true)
	if err != nil {
		return nil, err
	}
	index := slices.IndexFunc(files, func(file *git.File) bool { return file.Filename == anchor.FileName })
	if index < 0 || anchor.LineEnd > uint(render.LineCount(files[index])) {
		return nil, ErrInvalidLineAnchor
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
	text := strings.ToValidUTF8(strings.Join(lines[start:end], "\n"), "\uFFFD")
	if len(text) <= maxExcerptBytes {
		return text
	}
	return strings.ToValidUTF8(text[:maxExcerptBytes], "")
}
