package render

import (
	"path/filepath"
	"strings"
	"sync"

	"github.com/rs/zerolog/log"
	"github.com/thomiceli/opengist/internal/git"
)

type RenderedFile interface {
	InternalType() string
}

type NonHighlightedFile struct {
	*git.File
	Type string `json:"type"`
}

func (r NonHighlightedFile) InternalType() string {
	return "NonHighlightedFile"
}

func RenderFiles(files []*git.File) []RenderedFile {
	const numWorkers = 10
	jobs := make(chan int, numWorkers)
	renderedFiles := make([]RenderedFile, len(files))
	var wg sync.WaitGroup

	worker := func() {
		for idx := range jobs {
			renderedFiles[idx] = processFile(files[idx])
		}
		wg.Done()
	}

	for i := 0; i < numWorkers; i++ {
		wg.Add(1)
		go worker()
	}

	for i := range files {
		jobs <- i
	}
	close(jobs)

	wg.Wait()

	return renderedFiles
}

// IsMarkdown reports whether the gist page renders a file of this name as
// Markdown.
func IsMarkdown(filename string) bool {
	return hasExtension(filename, ".md")
}

// IsMermaid reports whether the gist page renders a file of this name as a
// mermaid diagram.
func IsMermaid(filename string) bool {
	return hasExtension(filename, ".mmd")
}

// IsJupyter reports whether the gist page renders a file of this name as a
// Jupyter notebook.
func IsJupyter(filename string) bool {
	return hasExtension(filename, ".ipynb")
}

func hasExtension(filename string, extension string) bool {
	return strings.ToLower(filepath.Ext(filename)) == extension
}

// LineCount returns how many numbered lines the gist page shows for the file,
// or 0 when it shows the file another way, such as rendered Markdown, a
// notebook or an image.
func LineCount(file *git.File) int {
	if IsMarkdown(file.Filename) || IsMermaid(file.Filename) || IsJupyter(file.Filename) {
		return 0
	}

	highlighted, ok := processFile(file).(HighlightedFile)
	if !ok || highlighted.Content == "" {
		return 0
	}
	return len(highlighted.Lines)
}

func processFile(file *git.File) RenderedFile {
	mt := file.MimeType
	if mt.IsCSV() {
		rendered, err := renderCsvFile(file)
		if err != nil {
			rendered, err := highlightFile(file)
			if err != nil {
				log.Error().Err(err).Msg("Error rendering gist preview for " + file.Filename)
			}
			return rendered
		}
		return rendered
	} else if mt.IsText() && IsMarkdown(file.Filename) {
		rendered, err := renderMarkdownFile(file)
		if err != nil {
			log.Error().Err(err).Msg("Error rendering markdown file for " + file.Filename)
		}
		return rendered
	} else if mt.IsText() && IsMermaid(file.Filename) {
		rendered, err := renderMermaidFile(file)
		if err != nil {
			log.Error().Err(err).Msg("Error rendering mermaid file for " + file.Filename)
		}
		return rendered
	} else if mt.IsSVG() {
		rendered := renderSvgFile(file)
		return rendered
	} else if mt.CanBeEmbedded() {
		rendered := NonHighlightedFile{File: file, Type: mt.RenderType()}
		file.Content = ""
		return rendered
	} else if mt.CanBeRendered() {
		rendered, err := highlightFile(file)
		if err != nil {
			log.Error().Err(err).Msg("Error rendering gist preview for " + file.Filename)
		}
		return rendered
	} else {
		rendered := NonHighlightedFile{File: file, Type: mt.RenderType()}
		file.Content = ""
		return rendered
	}
}
