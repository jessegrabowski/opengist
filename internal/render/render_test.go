package render

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thomiceli/opengist/internal/git"
)

func TestUppercaseExtensionsRenderLikeLowercase(t *testing.T) {
	for _, filename := range []string{"notes.md", "NOTES.MD"} {
		file := &git.File{Filename: filename, Content: "# Notes", MimeType: git.DetectMimeType([]byte("# Notes"), filepath.Ext(filename))}
		require.Contains(t, processFile(file).(HighlightedFile).HTML, "<h1", filename)
	}
}

func TestLineCount(t *testing.T) {
	for name, tc := range map[string]struct {
		filename string
		content  string
		want     int
	}{
		"Code":                {"main.py", "a\nb", 2},
		"CodeTrailingNewline": {"main.py", "a\nb\n", 3},
		"EmptyCode":           {"main.py", "", 0},
		"Markdown":            {"notes.md", "a\nb", 0},
		"UppercaseMarkdown":   {"NOTES.MD", "a\nb", 0},
		"Mermaid":             {"graph.mmd", "graph TD\nA-->B", 0},
		"Notebook":            {"analysis.ipynb", "{\n}", 0},
		"Csv":                 {"table.csv", "a,b\n1,2", 0},
		"Binary":              {"image.png", "\x89PNG\r\n\x1a\n", 0},
	} {
		t.Run(name, func(t *testing.T) {
			file := &git.File{
				Filename: tc.filename,
				Content:  tc.content,
				MimeType: git.DetectMimeType([]byte(tc.content), filepath.Ext(tc.filename)),
			}
			require.Equal(t, tc.want, LineCount(file))
		})
	}
}
